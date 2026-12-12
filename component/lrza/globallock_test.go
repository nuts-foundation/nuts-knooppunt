package lrza

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// newLockTestComponent creates a component whose query directory is query. Each component is its own instance, with
// its own instance id.
func newLockTestComponent(t *testing.T, query *fakeLRZA) *Component {
	t.Helper()
	c, err := New(Config{LRZABaseUrl: "http://lrza.example/fhir", QueryBaseUrl: query.server.URL})
	require.NoError(t, err)
	return c
}

func lockIDOf(t *testing.T, c *Component) string {
	t.Helper()
	id, err := c.globalLockID()
	require.NoError(t, err)
	return id
}

// lockAsResource is the lock resource for record, as the query directory would store it.
func lockAsResource(t *testing.T, id string, record globalLockRecord) resource {
	t.Helper()
	data, err := json.Marshal(record.toBasic(id))
	require.NoError(t, err)
	var res resource
	require.NoError(t, json.Unmarshal(data, &res))
	return res
}

// installLock stores a lock in the query directory, as another instance would have written it.
func installLock(t *testing.T, query *fakeLRZA, id string, record globalLockRecord) {
	t.Helper()
	query.mux.Lock()
	defer query.mux.Unlock()
	query.put(lockAsResource(t, id, record))
}

// lockFields is a lock resource's content, read without the code under test.
type lockFields struct {
	holder         string
	sequence       int
	fullSyncSince  string
	completedClaim int
}

func lockFieldsOf(res resource) lockFields {
	var fields lockFields
	extensions, _ := res["extension"].([]any)
	for _, e := range extensions {
		extension := e.(map[string]any)
		switch extension["url"] {
		case globalLockHolderExtensionURL:
			fields.holder = extension["valueString"].(string)
		case globalLockSequenceExtensionURL:
			fields.sequence = int(extension["valueInteger"].(float64))
		case globalLockFullSyncSinceExtensionURL:
			fields.fullSyncSince = extension["valueInstant"].(string)
		case globalLockCompletedClaimExtensionURL:
			fields.completedClaim = int(extension["valueInteger"].(float64))
		}
	}
	return fields
}

// storedLock reads the lock straight from the fake.
func storedLock(t *testing.T, query *fakeLRZA, id string) lockFields {
	t.Helper()
	res := query.get("Basic/" + id)
	require.NotNil(t, res, "no lock in the query directory")
	return lockFieldsOf(res)
}

// lockReads counts the reads of the lock, for tests that wait until an instance polls it.
func lockReads(query *fakeLRZA, id string) int {
	return len(query.requestsTo(http.MethodGet, "/Basic/"+id))
}

func isTransaction(r recordedRequest) bool {
	return r.method == http.MethodPost && r.path == "/"
}

// captureLogs sends the default logger to a buffer for the duration of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(original) })
	return &logs
}

func TestAcquire_CreatesMissingLockThenClaims(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)

	lock, err := c.acquireGlobalLock(t.Context(), 0)

	require.NoError(t, err)
	creates := query.requestsTo(http.MethodPut, "/Basic/"+id)
	require.Len(t, creates, 1)
	assert.Empty(t, creates[0].header.Get("If-Match"), "the create is a plain PUT")
	stored := storedLock(t, query, id)
	assert.Equal(t, c.instanceID, stored.holder)
	assert.Equal(t, 1, stored.sequence)
	assert.Equal(t, "2", lock.record.version, "1 is the free lock, 2 the claim")
	claims := sentLockEntries(query, id)
	require.Len(t, claims, 1)
	assert.Equal(t, `W/"1"`, claims[0].ifMatch)
}

func TestAcquire_BringsBackDeletedLock(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{sequence: 7})
	query.deleteResource("Basic/" + id) // the delete is version 2

	lock, err := c.acquireGlobalLock(t.Context(), 0)

	require.NoError(t, err)
	stored := storedLock(t, query, id)
	assert.Equal(t, c.instanceID, stored.holder)
	assert.Equal(t, 1, stored.sequence, "a lock brought back starts afresh")
	assert.Equal(t, "4", lock.record.version, "3 is the free lock brought back, 4 the claim")
	claims := sentLockEntries(query, id)
	require.Len(t, claims, 1)
	assert.Equal(t, `W/"3"`, claims[0].ifMatch)
}

func TestAcquire_LockStillMissingAfterCreatingFails(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	query.onRequest = func(f *fakeLRZA, r recordedRequest) {
		if r.method == http.MethodGet && r.path == "/Basic/"+id {
			f.softDelete("Basic/" + id) // every read finds the lock deleted
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	_, err := c.acquireGlobalLock(ctx, 0)

	require.ErrorContains(t, err, "still missing after creating it")
	assert.Len(t, query.requestsTo(http.MethodGet, "/Basic/"+id), 2, "the read that found no lock, and the one after creating it")
	assert.Len(t, query.requestsTo(http.MethodPut, "/Basic/"+id), 1)
	assert.Empty(t, query.requestsTo(http.MethodPost, "/"), "no claim")
}

func TestAcquire_WaitsForLiveHolder(t *testing.T) {
	setDuration(t, &lockPollInterval, 10*time.Millisecond)
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "other", sequence: 1})
	logs := captureLogs(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := c.acquireGlobalLock(ctx, 0)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorContains(t, err, "other")
	assert.Equal(t, 1, strings.Count(logs.String(), "running on another Knooppunt instance"), "logged once, not on every poll")
	assert.Empty(t, sentLockEntries(query, id))
}

func TestAcquire_TakesOverExpiredLease(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "other", sequence: 9})
	query.setLastUpdated("Basic/"+id, time.Now().Add(-leaseDuration-time.Minute))
	logs := captureLogs(t)

	_, err := c.acquireGlobalLock(t.Context(), 0)

	require.NoError(t, err)
	stored := storedLock(t, query, id)
	assert.Equal(t, c.instanceID, stored.holder)
	assert.Equal(t, 10, stored.sequence)
	assert.Contains(t, logs.String(), `"level":"WARN"`)
	assert.Contains(t, logs.String(), "other")
}

func TestAcquire_ReclaimsOwnLeftoverLock(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: c.instanceID, sequence: 5})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	_, err := c.acquireGlobalLock(ctx, 0)

	require.NoError(t, err, "a live lock carrying the own instance id is left over from this process, not a reason to wait")
	stored := storedLock(t, query, id)
	assert.Equal(t, c.instanceID, stored.holder)
	assert.Equal(t, 6, stored.sequence, "claimed again")
}

func TestAcquire_RepeatedConflictsStop(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "other", sequence: 1})
	query.setLastUpdated("Basic/"+id, time.Now().Add(-leaseDuration-time.Minute))
	for range maxClaimConflicts + 1 {
		query.failNextMatching(isTransaction, http.StatusConflict)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	_, err := c.acquireGlobalLock(ctx, 0)

	require.Error(t, err)
	assert.NotErrorIs(t, err, context.DeadlineExceeded, "it gives up instead of spinning")
	assert.Len(t, query.requestsTo(http.MethodPost, "/"), maxClaimConflicts)
}

// A call that read sequence 5 when it came in is covered only by a completed sync whose claim came after that.
func TestAcquire_CoveredByLaterCompletedSync(t *testing.T) {
	observedSequence := 5
	testCases := []struct {
		name           string
		ownLeftover    bool
		completedClaim int
		wantCovered    bool
	}{
		{name: "claimed after the call came in", completedClaim: 6, wantCovered: true},
		{name: "claimed before the call came in", completedClaim: 5},
		{name: "own leftover lock is claimed anyway", ownLeftover: true, completedClaim: 6},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			query := newFakeQueryDirectory(t)
			c := newLockTestComponent(t, query)
			id := lockIDOf(t, c)
			stored := globalLockRecord{sequence: 8, completedClaim: tc.completedClaim}
			if tc.ownLeftover {
				stored.holder = c.instanceID
			}
			installLock(t, query, id, stored)

			lock, err := c.acquireGlobalLock(t.Context(), observedSequence)

			if tc.wantCovered {
				require.ErrorIs(t, err, errCoveredByLaterSync)
				assert.Empty(t, sentLockEntries(query, id), "no claim")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 9, lock.claim)
		})
	}
}

// Losing races to other instances is progress, not a claim the server keeps rejecting: each of them changed the lock.
func TestAcquire_LostRacesKeepClaiming(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	racesLost := 0
	query.onRequest = func(f *fakeLRZA, r recordedRequest) {
		if isTransaction(r) && racesLost < maxClaimConflicts {
			racesLost++
			// Another instance claimed the lock just before this claim arrived, and has released it since.
			f.put(lockAsResource(t, id, globalLockRecord{sequence: 10 * racesLost}))
		}
	}

	lock, err := c.acquireGlobalLock(t.Context(), 0)

	require.NoError(t, err)
	assert.Equal(t, 10*maxClaimConflicts+1, lock.claim)
	assert.Len(t, sentLockEntries(query, id), maxClaimConflicts+1, "every lost race, then the claim")
}

// After claims the server rejected at the same version, a last claim that loses to another instance is not a reason
// to give up: the lock changed, so the call reads it again.
func TestAcquire_LastConflictAfterRejectedClaims(t *testing.T) {
	testCases := []struct {
		name        string
		other       globalLockRecord
		wantCovered bool
	}{
		{name: "the other instance's sync completed", other: globalLockRecord{sequence: 7, completedClaim: 6}, wantCovered: true},
		{name: "the other instance's sync failed", other: globalLockRecord{sequence: 7}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			query := newFakeQueryDirectory(t)
			c := newLockTestComponent(t, query)
			id := lockIDOf(t, c)
			installLock(t, query, id, globalLockRecord{sequence: 5})
			for range maxClaimConflicts - 1 {
				query.failNextMatching(isTransaction, http.StatusConflict)
			}
			claims := 0
			query.onRequest = func(f *fakeLRZA, r recordedRequest) {
				if isTransaction(r) {
					claims++
					if claims == maxClaimConflicts {
						// Another instance claimed the lock at 6 just before this claim arrived, and released it.
						f.put(lockAsResource(t, id, tc.other))
					}
				}
			}

			lock, err := c.acquireGlobalLock(t.Context(), 5)

			if tc.wantCovered {
				require.ErrorIs(t, err, errCoveredByLaterSync)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 8, lock.claim)
		})
	}
}

func TestAcquire_LostClaimResponseReturnsError(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	query.dropResponseOfNextMatching(isTransaction)

	_, err := c.acquireGlobalLock(t.Context(), 0)

	require.Error(t, err)
	writes := sentLockEntries(query, id)
	require.Len(t, writes, 2, "one claim, then one release: no reclaim in the same call")
	assert.Empty(t, storedLock(t, query, id).holder, "the claim was applied, so the lock it turned out to hold is released")
}

func TestGlobalLockFromBasic_Malformed(t *testing.T) {
	holder := func(value *string) fhir.Extension {
		return fhir.Extension{Url: globalLockHolderExtensionURL, ValueString: value}
	}
	fullSyncSince := func(value string) fhir.Extension {
		return fhir.Extension{Url: globalLockFullSyncSinceExtensionURL, ValueInstant: &value}
	}
	completedClaim := func(value int) fhir.Extension {
		return fhir.Extension{Url: globalLockCompletedClaimExtensionURL, ValueInteger: &value}
	}
	adding := func(extensions ...fhir.Extension) func(*fhir.Basic) {
		return func(basic *fhir.Basic) { basic.Extension = append(basic.Extension, extensions...) }
	}
	testCases := map[string]func(*fhir.Basic){
		"no version":                             func(basic *fhir.Basic) { basic.Meta.VersionId = nil },
		"no lastUpdated":                         func(basic *fhir.Basic) { basic.Meta.LastUpdated = nil },
		"holder without a value":                 adding(holder(nil)),
		"empty holder":                           adding(holder(new(""))),
		"second holder":                          adding(holder(new("a")), holder(new("b"))),
		"no sequence":                            func(basic *fhir.Basic) { basic.Extension = nil },
		"negative sequence":                      func(basic *fhir.Basic) { basic.Extension[0].ValueInteger = new(-1) },
		"second full sync boundary":              adding(fullSyncSince("2026-12-10T10:00:00Z"), fullSyncSince("2026-12-10T11:00:00Z")),
		"negative completed claim":               adding(completedClaim(-1)),
		"completed claim not below the sequence": adding(completedClaim(9)),
		"second completed claim":                 adding(completedClaim(3), completedClaim(4)),
	}
	valid := func() fhir.Basic {
		basic := globalLockRecord{sequence: 9}.toBasic("lock")
		basic.Meta.VersionId, basic.Meta.LastUpdated = new("1"), new("2026-12-10T10:00:00Z")
		return basic
	}
	_, err := globalLockFromBasic(valid())
	require.NoError(t, err)
	for name, edit := range testCases {
		t.Run(name, func(t *testing.T) {
			basic := valid()
			edit(&basic)

			_, err := globalLockFromBasic(basic)

			require.ErrorIs(t, err, errMalformedGlobalLock)
		})
	}
}

func TestAcquire_MalformedLockDoesNotClaim(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "other", sequence: 9})
	query.mux.Lock()
	query.resources["Basic/"+id]["extension"] = []any{} // no sequence
	query.mux.Unlock()

	_, err := c.acquireGlobalLock(t.Context(), 0)

	require.ErrorIs(t, err, errMalformedGlobalLock)
	assert.Empty(t, query.requestsTo(http.MethodPost, "/"))
}

func TestAcquire_ReadErrorDoesNotClaim(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	query.failNextMatching(func(r recordedRequest) bool { return r.method == http.MethodGet }, http.StatusInternalServerError)

	_, err := c.acquireGlobalLock(t.Context(), 0)

	require.Error(t, err)
	assert.Empty(t, query.requestsTo(http.MethodPost, "/"))
}

func TestVersionFromResponse(t *testing.T) {
	testCases := []struct {
		name     string
		etag     string
		location string
		version  string // empty: an error
	}{
		{name: "bare version", etag: "3", version: "3"},
		{name: "quoted version", etag: `"3"`, version: "3"},
		{name: "weak ETag", etag: `W/"3"`, version: "3"},
		{name: "empty weak ETag", etag: `W/""`},
		{name: "empty weak ETag, location", etag: `W/""`, location: "Basic/lock/_history/3", version: "3"},
		{name: "relative location only", location: "Basic/lock/_history/3", version: "3"},
		{name: "absolute location only", location: "http://query.example/fhir/Basic/lock/_history/3", version: "3"},
		{name: "ETag and location agree", etag: `W/"3"`, location: "Basic/lock/_history/3", version: "3"},
		{name: "ETag and location disagree", etag: `W/"3"`, location: "Basic/lock/_history/4"},
		{name: "location of another resource", location: "Basic/other/_history/3"},
		{name: "neither"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			response := &fhir.BundleEntryResponse{Status: "200 OK"}
			if tc.etag != "" {
				response.Etag = &tc.etag
			}
			if tc.location != "" {
				response.Location = &tc.location
			}

			version, err := versionFromResponse(response, "Basic/lock")

			if tc.version == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.version, version)
		})
	}
}

func TestLockedTransaction_UntrustedResponseFails(t *testing.T) {
	testCases := map[string]map[string]any{
		"wrong type, right count": {"resourceType": "Bundle", "type": "batch-response", "entry": []any{
			map[string]any{"response": map[string]any{"status": "201 Created", "etag": "1"}},
			map[string]any{"response": map[string]any{"status": "200 OK", "etag": "2"}},
		}},
		"right type, wrong count": {"resourceType": "Bundle", "type": "transaction-response", "entry": []any{
			map[string]any{"response": map[string]any{"status": "200 OK", "etag": "2"}},
		}},
	}
	for name, pageResponse := range testCases {
		t.Run(name, func(t *testing.T) {
			query := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, pageResponse)
			}))
			t.Cleanup(query.Close)
			c, err := New(Config{LRZABaseUrl: "http://lrza.example/fhir", QueryBaseUrl: query.URL})
			require.NoError(t, err)
			lock := &heldGlobalLock{id: "lock", record: globalLockRecord{version: "1", holder: c.instanceID, sequence: 1}}
			next := lock.record
			next.sequence++

			_, err = c.applyLockedTransaction(t.Context(), lock, []fhir.BundleEntry{organizationEntry(t, "org-1")}, next)

			require.Error(t, err)
			assert.Equal(t, "1", lock.record.version, "an unchecked response doesn't move the acknowledged version")
		})
	}
}

func organizationEntry(t *testing.T, id string) fhir.BundleEntry {
	t.Helper()
	data, err := json.Marshal(map[string]any{"resourceType": "Organization", "id": id})
	require.NoError(t, err)
	return fhir.BundleEntry{Resource: data, Request: &fhir.BundleEntryRequest{Method: fhir.HTTPVerbPUT, Url: "Organization/" + id}}
}

func TestLockedTransaction_DataAndLockEntry(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	lock, err := c.acquireGlobalLock(t.Context(), 0)
	require.NoError(t, err)
	data := organizationEntry(t, "org-1")
	next := lock.record
	next.sequence++

	responses, err := c.applyLockedTransaction(t.Context(), lock, []fhir.BundleEntry{data}, next)

	require.NoError(t, err)
	require.Len(t, responses, 1, "only the data entry's response")
	assert.Equal(t, "3", lock.record.version, "the lock entry's new version")
	assert.Equal(t, 2, lock.record.sequence)
	assert.Equal(t, 2, storedLock(t, query, lock.id).sequence)
	run := &syncRun{tx: fhir.Bundle{Entry: []fhir.BundleEntry{data}}}
	run.tallyTransactionResult(fhir.Bundle{Entry: responses})
	assert.Equal(t, 1, run.report.CountCreated)
	assert.Empty(t, run.report.Warnings)
}
