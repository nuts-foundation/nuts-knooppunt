package lrza

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nuts-foundation/nuts-knooppunt/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newGlobalLockComponent creates an instance syncing source into query.
func newGlobalLockComponent(t *testing.T, sourceURL string, query *fakeLRZA) *Component {
	t.Helper()
	c, err := New(Config{LRZABaseUrl: sourceURL, QueryBaseUrl: query.server.URL})
	require.NoError(t, err)
	return c
}

func syncStateIDOf(t *testing.T, c *Component) string {
	t.Helper()
	id, err := c.syncStateID()
	require.NoError(t, err)
	return id
}

// installSyncState stores a sync-state, so the next sync is incremental from at.
func installSyncState(t *testing.T, c *Component, query *fakeLRZA, at time.Time) {
	t.Helper()
	entry, err := c.syncStateEntry(at, "")
	require.NoError(t, err)
	var res resource
	require.NoError(t, json.Unmarshal(entry.Resource, &res))
	query.mux.Lock()
	defer query.mux.Unlock()
	query.put(res)
}

// sentLockEntry is a lock write as sent in a transaction.
type sentLockEntry struct {
	holder   string
	sequence int
	ifMatch  string
	// dataEntries counts the transaction's other entries: a page has some, a claim, renewal or release none.
	dataEntries int
}

// sentLockEntries returns the lock writes of all recorded transactions, in order.
func sentLockEntries(t *testing.T, query *fakeLRZA, id string) []sentLockEntry {
	t.Helper()
	var result []sentLockEntry
	for _, r := range query.requestsTo(http.MethodPost, "/") {
		var bundle struct {
			Entry []struct {
				Resource map[string]any `json:"resource"`
				Request  struct {
					Url     string `json:"url"`
					IfMatch string `json:"ifMatch"`
				} `json:"request"`
			} `json:"entry"`
		}
		require.NoError(t, json.Unmarshal(r.body, &bundle))
		var entry *sentLockEntry
		data := 0
		for _, e := range bundle.Entry {
			if e.Request.Url != "Basic/"+id {
				if !strings.HasPrefix(e.Request.Url, "Basic/") {
					data++
				}
				continue
			}
			holder, sequence := lockFieldsOf(e.Resource)
			entry = &sentLockEntry{holder: holder, sequence: sequence, ifMatch: e.Request.IfMatch}
		}
		if entry != nil {
			entry.dataEntries = data
			result = append(result, *entry)
		}
	}
	return result
}

// isTransactionWith reports whether r is a transaction with an entry for reference.
func isTransactionWith(reference string) func(recordedRequest) bool {
	return func(r recordedRequest) bool {
		return isTransaction(r) && strings.Contains(string(r.body), `"url":"`+reference+`"`)
	}
}

// newEmptyHistorySource returns a source directory whose Organization history has pages empty pages, calling
// beforePage (when set) before it serves each. Every other feed is a single empty page.
func newEmptyHistorySource(t *testing.T, pages int, beforePage func(page int)) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bundle := map[string]any{"resourceType": "Bundle", "type": "history"}
		if r.URL.Path == "/Organization/_history" {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			if beforePage != nil {
				beforePage(page)
			}
			if page+1 < pages {
				bundle["link"] = []any{map[string]any{"relation": "next", "url": fmt.Sprintf("%s/Organization/_history?page=%d", server.URL, page+1)}}
			}
		}
		writeJSON(w, http.StatusOK, bundle)
	}))
	t.Cleanup(server.Close)
	return server
}

// maxPause bounds how long pausingAt holds a request, so a test that fails before calling resume doesn't hang in
// the server's Close (cleanups run last-in first-out, and the source's Close runs before this one's resume).
const maxPause = 10 * time.Second

// pausingAt returns a beforePage callback that blocks the first request for page until the returned resume is
// called (or maxPause passed), and a channel that closes when that request arrives.
func pausingAt(t *testing.T, page int) (beforePage func(int), arrived <-chan struct{}, resume func()) {
	t.Helper()
	arrivedChannel, gate := make(chan struct{}), make(chan struct{})
	var arrivedOnce, resumeOnce sync.Once
	resume = func() { resumeOnce.Do(func() { close(gate) }) }
	t.Cleanup(resume)
	beforePage = func(p int) {
		if p != page {
			return
		}
		first := false
		arrivedOnce.Do(func() { first = true; close(arrivedChannel) })
		if first {
			select {
			case <-gate:
			case <-time.After(maxPause):
			}
		}
	}
	return beforePage, arrivedChannel, resume
}

func TestSync_SecondInstanceWaitsForFirst(t *testing.T) {
	setDuration(t, &lockPollInterval, 10*time.Millisecond)
	beforePage, atPageOne, resume := pausingAt(t, 1)
	source := newGatedPagingSource(t, 2, beforePage)
	query := newFakeQueryDirectory(t)
	a, b := newGlobalLockComponent(t, source.URL, query), newGlobalLockComponent(t, source.URL, query)
	id := lockIDOf(t, a)
	aDone, bDone := make(chan error, 1), make(chan error, 1)

	go func() { _, err := a.update(context.Background()); aDone <- err }()
	<-atPageOne
	readsBefore := lockReads(query, id)
	go func() { _, err := b.update(context.Background()); bDone <- err }()
	// B reads the lock when it comes in, when it tries to claim it, and when it polls.
	require.Eventually(t, func() bool { return lockReads(query, id) >= readsBefore+3 }, 5*time.Second, time.Millisecond, "B polls the lock while A holds it")
	resume()

	require.NoError(t, <-aDone)
	require.NoError(t, <-bDone)
	writes := sentLockEntries(t, query, id)
	release := slices.IndexFunc(writes, func(w sentLockEntry) bool { return w.holder == "" })
	require.NotEqual(t, -1, release, "A released the lock")
	bClaimed := false
	for i, w := range writes {
		if w.holder == b.instanceID {
			assert.Greater(t, i, release, "B wrote nothing, data included, before A released")
			bClaimed = true
		}
	}
	assert.True(t, bClaimed, "B ran a sync of its own after A")
	holder, _ := storedLockFields(t, query, id)
	assert.Empty(t, holder, "B's sync released the lock too")
}

// The global lock can't keep two syncs in one instance apart: they share a holder, so the second takes the lock as its
// own leftover. processLock makes the second wait.
func TestSync_SecondSyncInSameInstanceWaits(t *testing.T) {
	beforePage, atPageOne, resume := pausingAt(t, 1)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newGatedPagingSource(t, 2, beforePage).URL, query)
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)

	go func() { _, err := c.update(t.Context()); firstDone <- err }()
	<-atPageOne
	transactionsBefore := len(query.requestsTo(http.MethodPost, "/"))
	go func() { _, err := c.update(t.Context()); secondDone <- err }()

	assert.Never(t, func() bool { return len(query.requestsTo(http.MethodPost, "/")) > transactionsBefore }, 200*time.Millisecond, 5*time.Millisecond, "the second sync writes nothing while the first runs")
	resume()
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)
}

// Calls that come in while an incremental sync runs share the next sync: the first of them runs it, and it covers the
// others. The running sync claimed before they came in, so it covers none of them.
func TestSync_CallsDuringASyncShareTheNextOne(t *testing.T) {
	// Renew on every page, so the running sync writes the lock after the calls came in: it must record its claim,
	// not its last write.
	setDuration(t, &lockRenewInterval, 0)
	beforePage, atPageOne, resume := pausingAt(t, 1)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newEmptyHistorySource(t, 2, beforePage).URL, query)
	installSyncState(t, c, query, time.Now().Add(-time.Hour))
	id := lockIDOf(t, c)
	firstDone, waitingDone := make(chan error, 1), make(chan api.TriggerLrzaSyncResponseObject, 2)

	go func() { _, err := c.update(t.Context()); firstDone <- err }()
	<-atPageOne
	readsBefore := lockReads(query, id)
	for range 2 {
		go func() {
			response, _ := c.TriggerLrzaSync(t.Context(), api.TriggerLrzaSyncRequestObject{})
			waitingDone <- response
		}()
	}
	require.Eventually(t, func() bool { return lockReads(query, id) == readsBefore+2 }, 5*time.Second, time.Millisecond, "both calls read the lock when they come in")
	resume()

	require.NoError(t, <-firstDone)
	var statuses []api.DirectoryUpdateReportStatus
	for range 2 {
		response := <-waitingDone
		require.IsType(t, api.TriggerLrzaSync200JSONResponse{}, response, "sync failed: %+v", response)
		statuses = append(statuses, response.(api.TriggerLrzaSync200JSONResponse).Status)
	}
	assert.ElementsMatch(t, []api.DirectoryUpdateReportStatus{api.Completed, api.Covered}, statuses, "one waiting call runs the next sync, which covers the other")
	assert.Equal(t, 2, releasesOf(t, query, id), "two syncs in all")
}

// A call waiting for another instance's sync is covered once a sync claimed after it came in has completed.
func TestSync_WaitingCallCoveredByAnotherInstance(t *testing.T) {
	setDuration(t, &lockPollInterval, 5*time.Millisecond)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "a", sequence: 5})
	done := make(chan api.TriggerLrzaSyncResponseObject, 1)

	go func() {
		response, _ := c.TriggerLrzaSync(t.Context(), api.TriggerLrzaSyncRequestObject{})
		done <- response
	}()
	require.Eventually(t, func() bool { return lockReads(query, id) >= 3 }, 5*time.Second, time.Millisecond, "the call came in and waits for a")
	// a released the lock, then b claimed it at 7 and completed.
	installLock(t, query, id, globalLockRecord{sequence: 9, completedClaim: 7})

	assert.Equal(t, api.TriggerLrzaSync200JSONResponse{Status: api.Covered}, <-done)
	assert.Empty(t, lockEntryRequests(t, query, id), "it writes nothing")
}

func TestSync_FinalSaveAndReleaseInOneTransaction(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 2).URL, query)
	stateReference, lockID := "Basic/"+syncStateIDOf(t, c), lockIDOf(t, c)

	_, err := c.update(t.Context())

	require.NoError(t, err)
	writes := query.requestsTo(http.MethodPost, "/")
	save := -1
	for i, r := range writes {
		if isTransactionWith(stateReference)(r) {
			require.Equal(t, -1, save, "the time is saved once")
			save = i
		}
	}
	require.NotEqual(t, -1, save, "the time is saved")
	assert.Equal(t, len(writes)-1, save, "no lock write follows the save")
	require.Equal(t, 1, strings.Count(string(writes[save].body), `"url":"Basic/`+lockID+`"`), "the time is saved in a transaction that writes the lock once")
	lockWrites := sentLockEntriesOf(t, writes[save], lockID)
	assert.Empty(t, lockWrites[0].holder, "that lock write is the release")
	assert.Zero(t, storedCompletedClaim(t, query, lockID), "a full sync covers no call: it can't see deletions")
	assert.Empty(t, markerInTransaction(t, writes[save], lockID), "it removes the full sync's boundary")
}

func TestRelease_RecoveryStaysWithinReleaseTimeout(t *testing.T) {
	setDuration(t, &releaseTimeout, 100*time.Millisecond)
	query := newFakeQueryDirectory(t)
	c := newLockTestComponent(t, query)
	id := lockIDOf(t, c)
	lock, err := c.acquireGlobalLock(t.Context(), globalLockRecord{})
	require.NoError(t, err)
	releaseResponse := query.holdResponseOfNextMatching(isReleaseOf(id))
	defer releaseResponse()
	readsBefore := lockReads(query, id)

	c.releaseGlobalLockBestEffort(t.Context(), lock)

	assert.Equal(t, readsBefore, lockReads(query, id), "the stalled release used up releaseTimeout, so no recovery read follows")
}

func TestSync_TakeoverMidRun(t *testing.T) {
	source := newGatedPagingSource(t, 3, nil)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, source.URL, query)
	id := lockIDOf(t, c)
	pages := 0
	query.onRequest = func(f *fakeLRZA, r recordedRequest) {
		if isDataTransaction(r) {
			pages++
			if pages == 2 {
				// Another instance takes the lock over just before the second page arrives.
				f.put(lockAsResource(t, id, globalLockRecord{holder: "other", sequence: 10}))
			}
		}
	}

	report, err := c.update(t.Context())

	require.ErrorIs(t, err, errGlobalLockLost)
	assert.Equal(t, 1, report.CountCreated, "the first page is in the report")
	assert.Equal(t, 1, organizations(query), "the second page is absent")
	assert.Nil(t, query.get("Basic/"+syncStateIDOf(t, c)), "no synced-up-to time saved")
	holder, _ := storedLockFields(t, query, id)
	assert.Equal(t, "other", holder)
}

func TestSync_EarlyTakeoverRejectsOldHolder(t *testing.T) {
	beforePage, atPageOne, resume := pausingAt(t, 1)
	source := newGatedPagingSource(t, 2, beforePage)
	query := newFakeQueryDirectory(t)
	a, b := newGlobalLockComponent(t, source.URL, query), newGlobalLockComponent(t, source.URL, query)
	id := lockIDOf(t, a)
	aDone := make(chan error, 1)

	go func() { _, err := a.update(context.Background()); aDone <- err }()
	<-atPageOne
	// B's clock runs far ahead: A's lease looks expired to B while A is alive.
	query.setLastUpdated("Basic/"+id, time.Now().Add(-time.Hour))
	_, err := b.acquireGlobalLock(t.Context(), globalLockRecord{})
	require.NoError(t, err)
	resume()

	require.ErrorIs(t, <-aDone, errGlobalLockLost)
	assert.Equal(t, 1, organizations(query), "A's page after the takeover is absent")
	holder, _ := storedLockFields(t, query, id)
	assert.Equal(t, b.instanceID, holder)
}

func TestSync_ReleasesAfterFailure(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	installLock(t, query, lockIDOf(t, c), globalLockRecord{sequence: 5, completedClaim: 4})
	query.failNextMatching(isDataTransaction, http.StatusInternalServerError)

	_, err := c.update(t.Context())

	require.Error(t, err)
	holder, _ := storedLockFields(t, query, lockIDOf(t, c))
	assert.Empty(t, holder)
	assert.Equal(t, 4, storedCompletedClaim(t, query, lockIDOf(t, c)), "a failed sync covers no call")
}

func TestSync_EmptyPagesRenewOncePerInterval(t *testing.T) {
	setDuration(t, &lockRenewInterval, 50*time.Millisecond)
	const pages = 15
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newEmptyHistorySource(t, pages, func(int) { time.Sleep(20 * time.Millisecond) }).URL, query)
	installSyncState(t, c, query, time.Now().Add(-time.Hour))

	_, err := c.update(t.Context())

	require.NoError(t, err)
	renewals := 0
	for _, w := range sentLockEntries(t, query, lockIDOf(t, c)) {
		if w.holder != "" && w.dataEntries == 0 && w.sequence > 1 {
			renewals++
		}
	}
	assert.Positive(t, renewals, "the lease is renewed during a long run of empty pages")
	assert.Less(t, renewals, pages, "not on every page")
}

func TestSync_DeletedSyncStateDuringSyncFailsSave(t *testing.T) {
	source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
	c := newTestComponent(t, source, func(config *Config) { config.QueryBaseUrl = query.server.URL })
	_, err := c.update(t.Context())
	require.NoError(t, err)
	stateID := syncStateIDOf(t, c)
	query.onRequest = func(f *fakeLRZA, r recordedRequest) {
		if isDataTransaction(r) {
			// The operator deletes the sync-state to force a full sync while this sync runs.
			f.softDelete("Basic/" + stateID)
			f.onRequest = nil
		}
	}

	_, err = c.update(t.Context())

	require.ErrorContains(t, err, "failed to write LRZA synced-up-to time")
	status, _ := getFromFake(t, query, "/Basic/"+stateID)
	assert.Equal(t, http.StatusGone, status, "the delete stands, so the next sync is a full one")
	holder, _ := storedLockFields(t, query, lockIDOf(t, c))
	assert.Empty(t, holder, "the best-effort release freed the lock")
}

func TestSync_SyncStateWithoutVersionFails(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	installSyncState(t, c, query, time.Now().Add(-time.Hour))
	query.mux.Lock()
	delete(query.resources["Basic/"+syncStateIDOf(t, c)]["meta"].(map[string]any), "versionId")
	query.mux.Unlock()

	_, err := c.update(t.Context())

	require.ErrorContains(t, err, "version")
	assert.Zero(t, organizations(query))
}

func TestRelease_AfterLostPageResponse(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	query.dropResponseOfNextMatching(isDataTransaction)

	_, err := c.update(t.Context())

	require.Error(t, err)
	holder, sequence := storedLockFields(t, query, lockIDOf(t, c))
	assert.Empty(t, holder, "released from the body read after the lost response")
	assert.Equal(t, 3, sequence, "claim 1, the page whose response was lost 2, the release 3")
}

func TestRelease_AfterLostFinalResponse(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	id := lockIDOf(t, c)
	query.dropResponseOfNextMatching(isTransactionWith("Basic/" + syncStateIDOf(t, c)))

	_, err := c.update(t.Context())

	require.Error(t, err, "the caller can't know the outcome")
	assert.NotErrorIs(t, err, errGlobalLockLost, "this sync released the lock itself; nobody took it over")
	assert.NotNil(t, query.get("Basic/"+syncStateIDOf(t, c)), "the saved time survives")
	freeVersion := query.get("Basic/" + id).VersionID()
	holder, _ := storedLockFields(t, query, id)
	assert.Empty(t, holder)
	for _, w := range sentLockEntries(t, query, id) {
		assert.NotEqual(t, weakETag(freeVersion), w.ifMatch, "no write aimed at the free lock")
	}
}

func TestRelease_OtherClaimedBeforeRecoveryRead(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	id := lockIDOf(t, c)
	query.dropResponseOfNextMatching(isDataTransaction)
	otherClaim := lockAsResource(t, id, globalLockRecord{holder: "other", sequence: 20})
	query.onRequest = func(f *fakeLRZA, r recordedRequest) {
		if !isTransaction(r) || isDataTransaction(r) {
			return
		}
		for _, w := range sentLockEntriesOf(t, r, id) {
			if w.holder == "" {
				// Another instance claims the lock just as this sync tries to release it.
				f.put(otherClaim)
				f.onRequest = nil
			}
		}
	}

	_, err := c.update(t.Context())

	require.Error(t, err)
	holder, sequence := storedLockFields(t, query, id)
	assert.Equal(t, "other", holder)
	assert.Equal(t, 20, sequence)
	query.mux.Lock()
	last := query.requests[len(query.requests)-1]
	query.mux.Unlock()
	assert.Equal(t, http.MethodGet, last.method, "the read that saw the other holder is the last request")
}

// sentLockEntriesOf parses the lock entries of one recorded transaction.
func sentLockEntriesOf(t *testing.T, r recordedRequest, id string) []sentLockEntry {
	t.Helper()
	single := &fakeLRZA{requests: []recordedRequest{r}}
	return sentLockEntries(t, single, id)
}

func TestSync_EveryLockWriteChangesTheLock(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 3).URL, query)

	_, err := c.update(t.Context())

	require.NoError(t, err)
	writes := sentLockEntries(t, query, lockIDOf(t, c))
	require.Greater(t, len(writes), 3, "the claim, the pages and the release")
	for i := 1; i < len(writes); i++ {
		assert.Equal(t, writes[i-1].sequence+1, writes[i].sequence, "write %d changes the lock", i)
	}
}

func TestSync_TimersStartAfterClaim(t *testing.T) {
	setDuration(t, &pageTimeout, 100*time.Millisecond)
	setDuration(t, &lockPollInterval, 20*time.Millisecond)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	id := lockIDOf(t, c)
	installLock(t, query, id, globalLockRecord{holder: "other", sequence: 1})
	released := lockAsResource(t, id, globalLockRecord{sequence: 2})
	go func() {
		time.Sleep(300 * time.Millisecond)
		query.mux.Lock()
		defer query.mux.Unlock()
		query.put(released)
	}()

	_, err := c.update(t.Context())

	require.NoError(t, err, "waiting for the other instance longer than pageTimeout is not a stalled sync")
}
