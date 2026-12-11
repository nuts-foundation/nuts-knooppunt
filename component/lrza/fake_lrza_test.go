package lrza

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	libfhir "github.com/nuts-foundation/nuts-knooppunt/lib/fhirutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resource is shorthand for the generic FHIR resource the registration code works with.
type resource = libfhir.Resource

// fakeLRZA is an in-memory FHIR server standing in for the LRZA: read, search by identifier or
// primary-organization, create, versioned update honoring If-Match, and transactions resolving
// urn:uuid references. It records every request it receives.
type fakeLRZA struct {
	t      *testing.T
	server *httptest.Server

	mux       sync.Mutex
	resources map[string]resource // by "Type/id"
	nextID    int
	requests  []recordedRequest
	// failures holds status codes to answer the next requests with, in order, before handling them.
	// 0 lets that request through.
	failures []int
	// minimal makes creates and updates answer without the stored resource, as an LRZA ignoring
	// Prefer: return=representation would.
	minimal bool

	// hapi makes the fake behave like the HAPI Query Directory where the global lock depends on it: a deleted resource
	// answers 410, and every version gets a meta.lastUpdated. See newFakeQueryDirectory.
	hapi bool
	// deleted holds the version of the delete of each deleted resource, by "Type/id".
	deleted map[string]string
	// onRequest, if set, is called for every request with the mutex held, after recording it and before handling it.
	// It may change the fake's state directly (put, softDelete), but must not send requests to the fake.
	onRequest func(f *fakeLRZA, r recordedRequest)
	// failMatchers, dropMatchers and holdMatchers each act once, on the first request they match.
	failMatchers []failMatcher
	dropMatchers []func(recordedRequest) bool
	holdMatchers []holdMatcher
}

type failMatcher struct {
	match  func(recordedRequest) bool
	status int
}

type holdMatcher struct {
	match func(recordedRequest) bool
	gate  chan struct{}
}

type recordedRequest struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

func newFakeLRZA(t *testing.T, resources ...resource) *fakeLRZA {
	t.Helper()
	f := &fakeLRZA{t: t, resources: map[string]resource{}, deleted: map[string]string{}}
	for _, res := range resources {
		f.put(res.Clone())
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

// newFakeQueryDirectory returns a fake standing in for the HAPI Query Directory (see fakeLRZA.hapi).
func newFakeQueryDirectory(t *testing.T) *fakeLRZA {
	t.Helper()
	f := newFakeLRZA(t)
	f.hapi = true
	return f
}

// put stores a resource as a new version, returning that version. A deleted resource comes back with the version
// after its delete.
func (f *fakeLRZA) put(res resource) resource {
	version := 1
	if existing, ok := f.resources[res.Reference()]; ok {
		version, _ = strconv.Atoi(existing.VersionID())
		version++
	} else if deletedVersion, ok := f.deleted[res.Reference()]; ok {
		version, _ = strconv.Atoi(deletedVersion)
		version++
		delete(f.deleted, res.Reference())
	}
	meta, _ := res["meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		res["meta"] = meta
	}
	meta["versionId"] = strconv.Itoa(version)
	if f.hapi {
		meta["lastUpdated"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	f.resources[res.Reference()] = res
	return res
}

// softDelete deletes a resource as HAPI does: the delete is a new version, and the resource answers 410 afterwards.
func (f *fakeLRZA) softDelete(reference string) {
	existing, ok := f.resources[reference]
	if !ok {
		return
	}
	version, _ := strconv.Atoi(existing.VersionID())
	f.deleted[reference] = strconv.Itoa(version + 1)
	delete(f.resources, reference)
}

func (f *fakeLRZA) deleteResource(reference string) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.softDelete(reference)
}

// setLastUpdated overrides meta.lastUpdated of a resource's current version, to make a lock look older than it is.
func (f *fakeLRZA) setLastUpdated(reference string, at time.Time) {
	f.mux.Lock()
	defer f.mux.Unlock()
	if res, ok := f.resources[reference]; ok {
		res["meta"].(map[string]any)["lastUpdated"] = at.Format(time.RFC3339Nano)
	}
}

// failNextMatching answers the first request that match accepts with status, without handling it.
func (f *fakeLRZA) failNextMatching(match func(recordedRequest) bool, status int) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.failMatchers = append(f.failMatchers, failMatcher{match: match, status: status})
}

// dropResponseOfNextMatching handles the first request that match accepts, then answers 500 instead of its response,
// as if the response was lost after the server applied the request.
func (f *fakeLRZA) dropResponseOfNextMatching(match func(recordedRequest) bool) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.dropMatchers = append(f.dropMatchers, match)
}

// holdResponseOfNextMatching handles the first request that match accepts, then holds its response back, outside
// the mutex, until release is called (at the latest when the test ends).
func (f *fakeLRZA) holdResponseOfNextMatching(match func(recordedRequest) bool) (release func()) {
	f.mux.Lock()
	defer f.mux.Unlock()
	gate := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(gate) }) }
	f.t.Cleanup(release)
	f.holdMatchers = append(f.holdMatchers, holdMatcher{match: match, gate: gate})
	return release
}

// isDataTransaction reports whether r is a transaction with an entry for something other than a Basic: a page of the
// sync, as opposed to a lock write on its own.
func isDataTransaction(r recordedRequest) bool {
	if r.method != http.MethodPost || r.path != "/" {
		return false
	}
	var bundle struct {
		Entry []struct {
			Request struct {
				Url string `json:"url"`
			} `json:"request"`
		} `json:"entry"`
	}
	if json.Unmarshal(r.body, &bundle) != nil {
		return false
	}
	for _, entry := range bundle.Entry {
		if !strings.HasPrefix(entry.Request.Url, "Basic/") {
			return true
		}
	}
	return false
}

func (f *fakeLRZA) get(reference string) resource {
	f.mux.Lock()
	defer f.mux.Unlock()
	return f.resources[reference].Clone()
}

// requestsTo returns the recorded requests with the given method and path.
func (f *fakeLRZA) requestsTo(method, path string) []recordedRequest {
	f.mux.Lock()
	defer f.mux.Unlock()
	var result []recordedRequest
	for _, r := range f.requests {
		if r.method == method && r.path == path {
			result = append(result, r)
		}
	}
	return result
}

// writes returns the recorded POST and PUT requests.
func (f *fakeLRZA) writes() []recordedRequest {
	f.mux.Lock()
	defer f.mux.Unlock()
	var result []recordedRequest
	for _, r := range f.requests {
		if r.method == http.MethodPost || r.method == http.MethodPut {
			result = append(result, r)
		}
	}
	return result
}

func (f *fakeLRZA) failNext(statuses ...int) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.failures = append(f.failures, statuses...)
}

func (f *fakeLRZA) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	recorder := httptest.NewRecorder()
	drop, hold := f.serve(recorder, r, body)
	if hold != nil {
		<-hold
	}
	if drop {
		writeOutcome(w, http.StatusInternalServerError, "response lost after the request was applied")
		return
	}
	for key, values := range recorder.Header() {
		w.Header()[key] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}

// serve handles one request with the mutex held, and reports whether its response must be dropped or held back.
func (f *fakeLRZA) serve(w http.ResponseWriter, r *http.Request, body []byte) (drop bool, hold chan struct{}) {
	f.mux.Lock()
	defer f.mux.Unlock()
	recorded := recordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query(), header: r.Header.Clone(), body: body}
	f.requests = append(f.requests, recorded)
	if f.onRequest != nil {
		f.onRequest(f, recorded)
	}

	if len(f.failures) > 0 {
		status := f.failures[0]
		f.failures = f.failures[1:]
		if status != 0 {
			if status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "0")
			}
			writeOutcome(w, status, "injected failure")
			return false, nil
		}
	}
	for i, matcher := range f.failMatchers {
		if matcher.match(recorded) {
			f.failMatchers = append(f.failMatchers[:i], f.failMatchers[i+1:]...)
			writeOutcome(w, matcher.status, "injected failure")
			return false, nil
		}
	}
	for i, match := range f.dropMatchers {
		if match(recorded) {
			f.dropMatchers = append(f.dropMatchers[:i], f.dropMatchers[i+1:]...)
			drop = true
			break
		}
	}
	for i, matcher := range f.holdMatchers {
		if matcher.match(recorded) {
			f.holdMatchers = append(f.holdMatchers[:i], f.holdMatchers[i+1:]...)
			hold = matcher.gate
			break
		}
	}
	f.route(w, r, body)
	return drop, hold
}

func (f *fakeLRZA) route(w http.ResponseWriter, r *http.Request, body []byte) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "_history":
		// Only the current version is kept, so a type's history is its current resources.
		f.search(w, parts[0], r)
	case r.Method == http.MethodGet && len(parts) == 2:
		reference := parts[0] + "/" + parts[1]
		if _, deleted := f.deleted[reference]; deleted && f.hapi {
			writeOutcome(w, http.StatusGone, "deleted")
			return
		}
		res, ok := f.resources[reference]
		if !ok {
			writeOutcome(w, http.StatusNotFound, "not found")
			return
		}
		writeResource(w, http.StatusOK, res)
	case r.Method == http.MethodDelete && len(parts) == 2:
		f.softDelete(parts[0] + "/" + parts[1])
		writeOutcome(w, http.StatusOK, "deleted")
	case r.Method == http.MethodGet && len(parts) == 4 && parts[2] == "_history":
		// Only the current version is kept, so that's the only one that can be read.
		res, ok := f.resources[parts[0]+"/"+parts[1]]
		if !ok || res.VersionID() != parts[3] {
			writeOutcome(w, http.StatusNotFound, "version not found")
			return
		}
		writeResource(w, http.StatusOK, res)
	case r.Method == http.MethodGet && len(parts) == 1:
		f.search(w, parts[0], r)
	case r.Method == http.MethodPost && len(parts) == 1 && parts[0] == "":
		f.transaction(w, body)
	case r.Method == http.MethodPost && len(parts) == 1:
		var res resource
		if err := json.Unmarshal(body, &res); err != nil {
			writeOutcome(w, http.StatusBadRequest, err.Error())
			return
		}
		res["id"] = f.newID()
		stored := f.put(res)
		w.Header().Set("Location", f.server.URL+"/"+stored.Reference()+"/_history/"+stored.VersionID())
		f.writeWritten(w, http.StatusCreated, stored)
	case r.Method == http.MethodPut && len(parts) == 2:
		var res resource
		if err := json.Unmarshal(body, &res); err != nil {
			writeOutcome(w, http.StatusBadRequest, err.Error())
			return
		}
		if status, message := f.checkIfMatch(parts[0]+"/"+parts[1], r.Header.Get("If-Match")); status != 0 {
			writeOutcome(w, status, message)
			return
		}
		_, existed := f.resources[parts[0]+"/"+parts[1]]
		status := http.StatusOK
		if !existed {
			status = http.StatusCreated
		}
		f.writeWritten(w, status, f.put(res))
	default:
		writeOutcome(w, http.StatusBadRequest, "unsupported request")
	}
}

func (f *fakeLRZA) newID() string {
	f.nextID++
	return fmt.Sprintf("generated-%d", f.nextID)
}

func (f *fakeLRZA) checkIfMatch(reference, ifMatch string) (int, string) {
	if ifMatch == "" {
		return 0, ""
	}
	current, ok := f.resources[reference]
	if !ok || ifMatch != `W/"`+current.VersionID()+`"` {
		return http.StatusPreconditionFailed, "version conflict: " + ifMatch
	}
	return 0, ""
}

func (f *fakeLRZA) search(w http.ResponseWriter, resourceType string, r *http.Request) {
	var matches []any
	for _, res := range f.resources {
		if res.ResourceType() != resourceType {
			continue
		}
		if token := r.URL.Query().Get("identifier"); token != "" {
			found := false
			for _, identifier := range res.Identifiers() {
				if fmt.Sprintf("%v|%v", identifier["system"], identifier["value"]) == token {
					found = true
				}
			}
			if !found {
				continue
			}
		}
		if primary := r.URL.Query().Get("primary-organization"); primary != "" {
			organization, _ := res["organization"].(map[string]any)
			if organization["reference"] != primary {
				continue
			}
		}
		matches = append(matches, map[string]any{"resource": res, "search": map[string]any{"mode": "match"}})
	}
	writeJSON(w, http.StatusOK, map[string]any{"resourceType": "Bundle", "type": "searchset", "entry": matches})
}

// transaction applies a transaction all-or-nothing: every entry's ifMatch is checked first.
func (f *fakeLRZA) transaction(w http.ResponseWriter, body []byte) {
	var bundle struct {
		Type  string `json:"type"`
		Entry []struct {
			FullUrl  string   `json:"fullUrl"`
			Resource resource `json:"resource"`
			Request  struct {
				Method  string `json:"method"`
				Url     string `json:"url"`
				IfMatch string `json:"ifMatch"`
			} `json:"request"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &bundle); err != nil {
		writeOutcome(w, http.StatusBadRequest, err.Error())
		return
	}
	if f.hapi && bundle.Type != "transaction" {
		// A batch is applied entry by entry, so its preconditions fence nothing: refuse to pretend otherwise.
		writeOutcome(w, http.StatusBadRequest, "only transactions are supported, got "+bundle.Type)
		return
	}
	references := map[string]string{}
	for i, entry := range bundle.Entry {
		switch entry.Request.Method {
		case http.MethodPost:
			bundle.Entry[i].Resource["id"] = f.newID()
			references[entry.FullUrl] = entry.Resource.Reference()
		case http.MethodPut:
			if status, message := f.checkIfMatch(entry.Request.Url, entry.Request.IfMatch); status != 0 {
				writeOutcome(w, status, message)
				return
			}
		case http.MethodDelete:
		default:
			writeOutcome(w, http.StatusBadRequest, "unsupported transaction method "+entry.Request.Method)
			return
		}
	}
	var responseEntries []any
	for _, entry := range bundle.Entry {
		if entry.Request.Method == http.MethodDelete {
			f.softDelete(entry.Request.Url)
			responseEntries = append(responseEntries, map[string]any{"response": map[string]any{"status": "204 No Content"}})
			continue
		}
		replaceReferences(map[string]any(entry.Resource), references)
		status := "201 Created"
		if _, existed := f.resources[entry.Resource.Reference()]; existed {
			status = "200 OK"
		}
		stored := f.put(entry.Resource)
		responseEntries = append(responseEntries, map[string]any{
			"resource": stored,
			"response": map[string]any{
				"status":   status,
				"location": f.server.URL + "/" + stored.Reference() + "/_history/" + stored.VersionID(),
				"etag":     `W/"` + stored.VersionID() + `"`,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"resourceType": "Bundle", "type": "transaction-response", "entry": responseEntries})
}

func replaceReferences(value any, references map[string]string) {
	switch typed := value.(type) {
	case map[string]any:
		if ref, ok := typed["reference"].(string); ok {
			if replacement, ok := references[ref]; ok {
				typed["reference"] = replacement
			}
		}
		for _, child := range typed {
			replaceReferences(child, references)
		}
	case []any:
		for _, child := range typed {
			replaceReferences(child, references)
		}
	}
}

// writeWritten answers a create or update: with the stored resource, or without it when minimal.
func (f *fakeLRZA) writeWritten(w http.ResponseWriter, status int, res resource) {
	if !f.minimal {
		writeResource(w, status, res)
		return
	}
	w.Header().Set("ETag", `W/"`+res.VersionID()+`"`)
	w.WriteHeader(status)
}

func writeResource(w http.ResponseWriter, status int, res resource) {
	w.Header().Set("ETag", `W/"`+res.VersionID()+`"`)
	writeJSON(w, status, res)
}

func writeOutcome(w http.ResponseWriter, status int, diagnostics string) {
	writeJSON(w, status, map[string]any{
		"resourceType": "OperationOutcome",
		"issue":        []any{map[string]any{"severity": "error", "code": "processing", "diagnostics": diagnostics}},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/fhir+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// postTransaction sends a transaction bundle with the given entries to the fake, returning the status and body.
func postTransaction(t *testing.T, f *fakeLRZA, entries ...map[string]any) (int, map[string]any) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"resourceType": "Bundle", "type": "transaction", "entry": entries})
	require.NoError(t, err)
	resp, err := http.Post(f.server.URL+"/", "application/fhir+json", bytes.NewReader(data))
	require.NoError(t, err)
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

// getFromFake reads a path from the fake, returning the status and body.
func getFromFake(t *testing.T, f *fakeLRZA, path string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(f.server.URL + path)
	require.NoError(t, err)
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func putEntry(res resource, ifMatch string) map[string]any {
	request := map[string]any{"method": http.MethodPut, "url": res.Reference()}
	if ifMatch != "" {
		request["ifMatch"] = ifMatch
	}
	return map[string]any{"resource": res, "request": request}
}

func basicResource(id string) resource {
	return resource{"resourceType": "Basic", "id": id, "code": map[string]any{"text": "test"}}
}

func TestFakeQueryDirectory(t *testing.T) {
	t.Run("If-Match on a missing id is rejected", func(t *testing.T) {
		f := newFakeQueryDirectory(t)

		status, _ := postTransaction(t, f, putEntry(basicResource("x"), `W/"0"`))

		assert.Equal(t, http.StatusPreconditionFailed, status)
		assert.Nil(t, f.get("Basic/x"))
	})
	t.Run("If-Match on an existing id is checked", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		postTransaction(t, f, putEntry(basicResource("x"), ""))

		stale, _ := postTransaction(t, f, putEntry(basicResource("x"), `W/"0"`))
		current, _ := postTransaction(t, f, putEntry(basicResource("x"), `W/"1"`))

		assert.Equal(t, http.StatusPreconditionFailed, stale)
		assert.Equal(t, http.StatusOK, current)
	})
	t.Run("deleted resource answers 410 and comes back with a plain PUT", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		postTransaction(t, f, putEntry(basicResource("x"), ""))
		f.deleteResource("Basic/x")

		status, _ := getFromFake(t, f, "/Basic/x")
		assert.Equal(t, http.StatusGone, status)
		status, _ = postTransaction(t, f, putEntry(basicResource("x"), `W/"2"`))
		assert.Equal(t, http.StatusPreconditionFailed, status, "If-Match needs an existing version")
		status, _ = postTransaction(t, f, putEntry(basicResource("x"), ""))
		assert.Equal(t, http.StatusOK, status)
		assert.Equal(t, "3", f.get("Basic/x").VersionID(), "the version after the delete")
	})
	t.Run("DELETE entries in a transaction", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		postTransaction(t, f, putEntry(basicResource("x"), ""))

		status, _ := postTransaction(t, f, map[string]any{"request": map[string]any{"method": http.MethodDelete, "url": "Basic/x"}})

		assert.Equal(t, http.StatusOK, status)
		status, _ = getFromFake(t, f, "/Basic/x")
		assert.Equal(t, http.StatusGone, status)
	})
	t.Run("failNextMatching fails only a matching request", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		f.failNextMatching(func(r recordedRequest) bool { return r.method == http.MethodGet }, http.StatusInternalServerError)

		status, _ := postTransaction(t, f, putEntry(basicResource("x"), ""))
		assert.Equal(t, http.StatusOK, status)
		status, _ = getFromFake(t, f, "/Basic/x")
		assert.Equal(t, http.StatusInternalServerError, status)
		status, _ = getFromFake(t, f, "/Basic/x")
		assert.Equal(t, http.StatusOK, status)
	})
	t.Run("dropResponseOfNextMatching commits, then answers 500", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		f.dropResponseOfNextMatching(func(r recordedRequest) bool { return r.method == http.MethodPost })

		status, _ := postTransaction(t, f, putEntry(basicResource("x"), ""))

		assert.Equal(t, http.StatusInternalServerError, status)
		assert.Equal(t, "1", f.get("Basic/x").VersionID(), "the write was applied")
	})
	t.Run("holdResponseOfNextMatching applies first and answers on release", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		release := f.holdResponseOfNextMatching(func(r recordedRequest) bool { return r.method == http.MethodPost })
		answered := make(chan int, 1)
		go func() {
			status, _ := postTransaction(t, f, putEntry(basicResource("x"), ""))
			answered <- status
		}()

		require.Eventually(t, func() bool { return f.get("Basic/x") != nil }, time.Second, time.Millisecond, "applied while held")
		status, _ := getFromFake(t, f, "/Basic/x")
		assert.Equal(t, http.StatusOK, status, "other requests are served while one is held")
		select {
		case <-answered:
			t.Fatal("answered before release")
		case <-time.After(20 * time.Millisecond):
		}
		release()
		assert.Equal(t, http.StatusOK, <-answered)
	})
	t.Run("rejects a batch, whose entries would not be applied all-or-nothing", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		data, err := json.Marshal(map[string]any{"resourceType": "Bundle", "type": "batch", "entry": []any{putEntry(basicResource("x"), "")}})
		require.NoError(t, err)
		resp, err := http.Post(f.server.URL+"/", "application/fhir+json", bytes.NewReader(data))
		require.NoError(t, err)
		_ = resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Nil(t, f.get("Basic/x"))
	})
	t.Run("meta.lastUpdated is set on every version and setLastUpdated overrides it", func(t *testing.T) {
		f := newFakeQueryDirectory(t)
		postTransaction(t, f, putEntry(basicResource("x"), ""))
		first := f.get("Basic/x")["meta"].(map[string]any)["lastUpdated"]
		require.NotEmpty(t, first)

		at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
		f.setLastUpdated("Basic/x", at)

		assert.Equal(t, at.Format(time.RFC3339Nano), f.get("Basic/x")["meta"].(map[string]any)["lastUpdated"])
	})
}
