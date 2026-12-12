package lrza

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	gosync "sync" // the package already has a func sync (sync_test.go)
	"testing"
	"time"

	"github.com/nuts-foundation/nuts-knooppunt/test/e2e/harness"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The LRZA global lock (component/lrza/globallock.go) relies on how the Query Directory's FHIR server handles If-Match
// in transactions. These are its extension URLs, repeated here because the test pins the server, not the component.
const (
	contractExtensionBase     = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/"
	contractHolderExtension   = contractExtensionBase + "lrza-sync-lock-holder"
	contractSequenceExtension = contractExtensionBase + "lrza-sync-lock-sequence"
	contractMarkerExtension   = contractExtensionBase + "lrza-sync-lock-full-sync-since"
	contractCursorExtension   = contractExtensionBase + "lrza-synced-up-to"
)

type contractLock struct {
	holder   string
	sequence int
	marker   string
}

func contractLockResource(id string, lock contractLock) map[string]any {
	var extensions []any
	if lock.holder != "" {
		extensions = append(extensions, map[string]any{"url": contractHolderExtension, "valueString": lock.holder})
	}
	extensions = append(extensions, map[string]any{"url": contractSequenceExtension, "valueInteger": lock.sequence})
	if lock.marker != "" {
		extensions = append(extensions, map[string]any{"url": contractMarkerExtension, "valueInstant": lock.marker})
	}
	return map[string]any{
		"resourceType": "Basic", "id": id,
		"code":      map[string]any{"coding": []any{map[string]any{"system": "http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza", "code": "sync-lock"}}},
		"extension": extensions,
	}
}

func contractPut(resource map[string]any, ifMatch string) map[string]any {
	request := map[string]any{"method": "PUT", "url": fmt.Sprintf("%s/%s", resource["resourceType"], resource["id"])}
	if ifMatch != "" {
		request["ifMatch"] = ifMatch
	}
	return map[string]any{"resource": resource, "request": request}
}

type contractResponse struct {
	status int
	body   map[string]any
}

type contractClient struct {
	t    *testing.T
	base string
}

// send sends a request without test assertions, so it can run in a goroutine.
func (c contractClient) send(method, path string, body any) (contractResponse, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return contractResponse{}, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, strings.TrimSuffix(c.base, "/")+path, reader)
	if err != nil {
		return contractResponse{}, err
	}
	request.Header.Set("Accept", "application/fhir+json")
	if body != nil {
		request.Header.Set("Content-Type", "application/fhir+json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return contractResponse{}, err
	}
	defer response.Body.Close()
	var parsed map[string]any
	_ = json.NewDecoder(response.Body).Decode(&parsed)
	return contractResponse{status: response.StatusCode, body: parsed}, nil
}

func (c contractClient) do(method, path string, body any) contractResponse {
	c.t.Helper()
	response, err := c.send(method, path, body)
	require.NoError(c.t, err)
	return response
}

func contractTransaction(entries ...map[string]any) map[string]any {
	return map[string]any{"resourceType": "Bundle", "type": "transaction", "entry": entries}
}

func (c contractClient) transaction(entries ...map[string]any) contractResponse {
	c.t.Helper()
	return c.do(http.MethodPost, "", contractTransaction(entries...))
}

// stored reads a resource: its status, version, name and lock fields.
func (c contractClient) stored(reference string) (status int, version, name string, lock contractLock) {
	c.t.Helper()
	response := c.do(http.MethodGet, "/"+reference, nil)
	if response.status != http.StatusOK {
		return response.status, "", "", contractLock{}
	}
	meta, _ := response.body["meta"].(map[string]any)
	version, _ = meta["versionId"].(string)
	name, _ = response.body["name"].(string)
	extensions, _ := response.body["extension"].([]any)
	for _, e := range extensions {
		extension := e.(map[string]any)
		switch extension["url"] {
		case contractHolderExtension:
			lock.holder, _ = extension["valueString"].(string)
		case contractSequenceExtension:
			lock.sequence = int(extension["valueInteger"].(float64))
		case contractMarkerExtension:
			lock.marker, _ = extension["valueInstant"].(string)
		}
	}
	return response.status, version, name, lock
}

// requireVersionConflict fails on a success, and on a failure that isn't a version conflict (a validation error
// would mean the test is wrong, not that the server rejected a stale version).
func requireVersionConflict(t *testing.T, response contractResponse) {
	t.Helper()
	require.Contains(t, []int{http.StatusConflict, http.StatusPreconditionFailed}, response.status, "want a version conflict, got %d: %v", response.status, response.body)
}

// Test_QueryDirectoryLockContract pins the behavior of the Query Directory's FHIR server that the LRZA global lock
// relies on, so a server upgrade that changes it fails here. The subtests share one store, run in order and use their
// own ids.
func Test_QueryDirectoryLockContract(t *testing.T) {
	h := harness.Start(t)
	query := contractClient{t: t, base: h.MCSDQueryFHIRBaseURL.String()}
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	id := func(name string) string { return "contract-" + name + "-" + run }

	t.Run("stale ifMatch rejects the whole page", func(t *testing.T) {
		query.t = t
		x, lock := id("x1"), id("lock1")
		require.Equal(t, http.StatusOK, query.transaction(
			contractPut(map[string]any{"resourceType": "Organization", "id": x, "name": "before"}, ""),
			contractPut(contractLockResource(lock, contractLock{holder: "a", sequence: 1}), "")).status)
		require.Equal(t, http.StatusOK, query.transaction(contractPut(contractLockResource(lock, contractLock{holder: "a", sequence: 2}), `W/"1"`)).status)

		page := query.transaction(
			contractPut(map[string]any{"resourceType": "Organization", "id": x, "name": "after"}, ""),
			contractPut(contractLockResource(lock, contractLock{holder: "a", sequence: 3}), `W/"1"`))

		requireVersionConflict(t, page)
		_, xVersion, xName, _ := query.stored("Organization/" + x)
		assert.Equal(t, "1", xVersion)
		assert.Equal(t, "before", xName, "none of the page's entries were written")
		_, lockVersion, _, stored := query.stored("Basic/" + lock)
		assert.Equal(t, "2", lockVersion)
		assert.Equal(t, 2, stored.sequence)
	})

	t.Run("a plain PUT brings back a deleted lock, which If-Match then fences", func(t *testing.T) {
		query.t = t
		lock := id("lock3")
		require.Equal(t, http.StatusOK, query.transaction(contractPut(contractLockResource(lock, contractLock{sequence: 7}), "")).status)
		require.Equal(t, http.StatusOK, query.do(http.MethodDelete, "/Basic/"+lock, nil).status)
		status, _, _, _ := query.stored("Basic/" + lock)
		require.Equal(t, http.StatusGone, status)

		created := query.do(http.MethodPut, "/Basic/"+lock, contractLockResource(lock, contractLock{}))

		require.Contains(t, []int{http.StatusOK, http.StatusCreated}, created.status, "%v", created.body)
		status, version, _, stored := query.stored("Basic/" + lock)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, contractLock{}, stored)
		first := query.transaction(contractPut(contractLockResource(lock, contractLock{holder: "first", sequence: 1}), `W/"`+version+`"`))
		second := query.transaction(contractPut(contractLockResource(lock, contractLock{holder: "second", sequence: 1}), `W/"`+version+`"`))
		assert.Equal(t, http.StatusOK, first.status)
		requireVersionConflict(t, second)
		_, _, _, stored = query.stored("Basic/" + lock)
		assert.Equal(t, "first", stored.holder)
	})

	t.Run("concurrent claims on an existing lock: one winner", func(t *testing.T) {
		query.t = t
		lock := id("lock4")
		require.Equal(t, http.StatusOK, query.transaction(contractPut(contractLockResource(lock, contractLock{sequence: 1}), "")).status)

		const contenders = 10
		responses, errs := make([]contractResponse, contenders), make([]error, contenders)
		start := make(chan struct{})
		var wg gosync.WaitGroup
		for i := range contenders {
			wg.Go(func() {
				claim := contractPut(contractLockResource(lock, contractLock{holder: fmt.Sprintf("holder-%d", i), sequence: 2}), `W/"1"`)
				<-start
				responses[i], errs[i] = query.send(http.MethodPost, "", contractTransaction(claim))
			})
		}
		close(start)
		wg.Wait()

		winner := -1
		for i, response := range responses {
			require.NoError(t, errs[i])
			if response.status == http.StatusOK {
				require.Equal(t, -1, winner, "a second claim succeeded")
				winner = i
				continue
			}
			requireVersionConflict(t, response)
		}
		require.NotEqual(t, -1, winner, "no claim succeeded")
		_, version, _, stored := query.stored("Basic/" + lock)
		assert.Equal(t, "2", version)
		assert.Equal(t, fmt.Sprintf("holder-%d", winner), stored.holder)
	})

	t.Run("final transaction with a stale sync-state rolls back the release", func(t *testing.T) {
		query.t = t
		lock, state := id("lock6"), id("state6")
		const marker = "2026-12-10T10:00:00Z"
		syncState := func(cursor string) map[string]any {
			return map[string]any{
				"resourceType": "Basic", "id": state,
				"code":      map[string]any{"coding": []any{map[string]any{"system": "http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza", "code": "sync-state"}}},
				"extension": []any{map[string]any{"url": contractCursorExtension, "valueInstant": cursor}},
			}
		}
		require.Equal(t, http.StatusOK, query.transaction(
			contractPut(contractLockResource(lock, contractLock{holder: "h", sequence: 9, marker: marker}), ""),
			contractPut(syncState("2026-12-10T09:00:00Z"), "")).status)
		require.Equal(t, http.StatusOK, query.do(http.MethodDelete, "/Basic/"+state, nil).status, "the operator forces a full sync")

		final := query.transaction(
			contractPut(contractLockResource(lock, contractLock{sequence: 10}), `W/"1"`),
			contractPut(syncState("2026-12-10T11:00:00Z"), `W/"1"`))

		requireVersionConflict(t, final)
		stateStatus, _, _, _ := query.stored("Basic/" + state)
		assert.Equal(t, http.StatusGone, stateStatus, "the delete stands")
		_, version, _, stored := query.stored("Basic/" + lock)
		assert.Equal(t, "1", version, "the release rolled back with the save")
		assert.Equal(t, contractLock{holder: "h", sequence: 9, marker: marker}, stored)
	})
}
