package lrza

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// clockedSource is a source directory of Organizations whose clock the test sets. Its search serves one Organization
// per page in a fixed order and leaves deleted ones out; its history honors _since (inclusive) and lists a deletion
// as a DELETE entry only when the window includes it. Every response carries the clock in Bundle.meta.lastUpdated,
// unless noTimestamps is set.
type clockedSource struct {
	server *httptest.Server

	mux           sync.Mutex
	now           time.Time
	organizations []string
	updated       map[string]time.Time
	deleted       map[string]time.Time
	beforePage    func(page int)
	noTimestamps  bool
	sinceQueries  []string
}

func newClockedSource(t *testing.T, now time.Time, organizations ...string) *clockedSource {
	t.Helper()
	s := &clockedSource{now: now, organizations: organizations, updated: map[string]time.Time{}, deleted: map[string]time.Time{}}
	for _, id := range organizations {
		s.updated[id] = now.Add(-time.Hour)
	}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.server.Close)
	return s
}

func (s *clockedSource) setNow(now time.Time) {
	s.mux.Lock()
	defer s.mux.Unlock()
	s.now = now
}

func (s *clockedSource) deleteOrganization(id string, at time.Time) {
	s.mux.Lock()
	defer s.mux.Unlock()
	s.deleted[id] = at
}

func (s *clockedSource) historySinceQueries() []string {
	s.mux.Lock()
	defer s.mux.Unlock()
	return append([]string(nil), s.sinceQueries...)
}

func (s *clockedSource) handle(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if r.URL.Path == "/Organization" && s.beforePage != nil {
		s.beforePage(page)
	}
	s.mux.Lock()
	defer s.mux.Unlock()
	bundle := map[string]any{"resourceType": "Bundle", "type": "searchset"}
	if !s.noTimestamps {
		bundle["meta"] = map[string]any{"lastUpdated": s.now.Format(time.RFC3339Nano)}
	}
	var entries []any
	switch r.URL.Path {
	case "/Organization":
		if page < len(s.organizations) {
			id := s.organizations[page]
			if _, deleted := s.deleted[id]; !deleted {
				entries = append(entries, map[string]any{"resource": map[string]any{"resourceType": "Organization", "id": id}})
			}
		}
		if page+1 < len(s.organizations) {
			bundle["link"] = []any{map[string]any{"relation": "next", "url": fmt.Sprintf("%s/Organization?page=%d", s.server.URL, page+1)}}
		}
	case "/Organization/_history":
		bundle["type"] = "history"
		sinceText := r.URL.Query().Get("_since")
		s.sinceQueries = append(s.sinceQueries, sinceText)
		since, _ := time.Parse(time.RFC3339Nano, sinceText)
		for _, id := range s.organizations {
			if at, deleted := s.deleted[id]; deleted {
				if !at.Before(since) {
					entries = append(entries, map[string]any{"request": map[string]any{"method": "DELETE", "url": "Organization/" + id}})
				}
				continue
			}
			if !s.updated[id].Before(since) {
				entries = append(entries, map[string]any{
					"resource": map[string]any{"resourceType": "Organization", "id": id},
					"request":  map[string]any{"method": "PUT", "url": "Organization/" + id},
				})
			}
		}
	}
	if entries != nil {
		bundle["entry"] = entries
	}
	writeJSON(w, http.StatusOK, bundle)
}

// storedFullSyncSince reads the lock's full sync boundary straight from the fake ("" when absent).
func storedFullSyncSince(t *testing.T, query *fakeLRZA, id string) string {
	t.Helper()
	res := query.get("Basic/" + id)
	require.NotNil(t, res)
	for _, e := range res["extension"].([]any) {
		extension := e.(map[string]any)
		if extension["url"] == globalLockFullSyncSinceExtensionURL {
			return extension["valueInstant"].(string)
		}
	}
	return ""
}

func storedSyncedUpTo(t *testing.T, c *Component) string {
	t.Helper()
	syncedUpTo, _, err := c.loadSyncedUpTo(context.Background())
	require.NoError(t, err)
	if syncedUpTo.IsZero() {
		return ""
	}
	return syncedUpTo.UTC().Format(time.RFC3339Nano)
}

// sentFullSyncSince returns the full sync boundary carried by each lock write sent, in order ("" when absent), with
// whether that write carried data.
func sentFullSyncSince(t *testing.T, query *fakeLRZA, id string) (markers []string, withData []bool) {
	t.Helper()
	for _, r := range query.requestsTo(http.MethodPost, "/") {
		for _, w := range sentLockEntriesOf(t, r, id) {
			markers = append(markers, "")
			withData = append(withData, w.dataEntries > 0)
		}
		if len(markers) > 0 && markers[len(markers)-1] == "" {
			markers[len(markers)-1] = markerInTransaction(t, r, id)
		}
	}
	return markers, withData
}

// markerInTransaction returns the full sync boundary in a recorded transaction's lock entry ("" when absent).
func markerInTransaction(t *testing.T, r recordedRequest, id string) string {
	t.Helper()
	var bundle struct {
		Entry []struct {
			Resource struct {
				Extension []struct {
					Url          string `json:"url"`
					ValueInstant string `json:"valueInstant"`
				} `json:"extension"`
			} `json:"resource"`
			Request struct {
				Url string `json:"url"`
			} `json:"request"`
		} `json:"entry"`
	}
	require.NoError(t, json.Unmarshal(r.body, &bundle))
	for _, entry := range bundle.Entry {
		if entry.Request.Url != "Basic/"+id {
			continue
		}
		for _, extension := range entry.Resource.Extension {
			if extension.Url == globalLockFullSyncSinceExtensionURL {
				return extension.ValueInstant
			}
		}
	}
	return ""
}

var (
	t0 = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC) // A starts its full sync
	t1 = t0.Add(5 * time.Minute)                        // X is deleted upstream
	t2 = t0.Add(10 * time.Minute)                       // B starts over
)

// interruptedFullSync runs the scenario of an interrupted first full sync: A writes X and is parked; its lease
// expires; X (and, with alsoDeleteY, Y) is deleted upstream; B takes over and finishes; then A resumes. It returns
// the components and fakes for further checks, and A's error.
func interruptedFullSync(t *testing.T, alsoDeleteY bool) (source *clockedSource, query *fakeLRZA, a, b *Component, aErr error) {
	t.Helper()
	source = newClockedSource(t, t0, "x", "y")
	beforePage, atPageOne, resume := pausingAt(t, 1)
	source.beforePage = beforePage
	query = newFakeQueryDirectory(t)
	a, b = newGlobalLockComponent(t, source.server.URL, query), newGlobalLockComponent(t, source.server.URL, query)
	aDone := make(chan error, 1)
	go func() { _, err := a.update(context.Background()); aDone <- err }()
	<-atPageOne
	require.NotNil(t, query.get("Organization/"+localIDOf(t, a, "Organization", "x")), "A wrote X on its first page")

	query.setLastUpdated("Basic/"+lockIDOf(t, a), time.Now().Add(-time.Hour)) // A's lease expires while it is parked
	source.deleteOrganization("x", t1)
	if alsoDeleteY {
		source.deleteOrganization("y", t1)
	}
	source.setNow(t2)
	_, err := b.update(context.Background())
	require.NoError(t, err)
	resume()
	return source, query, a, b, <-aDone
}

func localIDOf(t *testing.T, c *Component, resourceType, id string) string {
	t.Helper()
	_, local, err := localID(c.config.LRZABaseUrl, resourceType, id)
	require.NoError(t, err)
	return local
}

func TestFullSyncSince_SurvivesTakeover(t *testing.T) {
	_, query, a, b, aErr := interruptedFullSync(t, false)

	require.ErrorIs(t, aErr, errGlobalLockLost, "A's next page after the takeover is rejected")
	assert.NotNil(t, query.get("Organization/"+localIDOf(t, a, "Organization", "x")), "B's full search doesn't see X, so X is still there")
	assert.Equal(t, t0.Format(time.RFC3339Nano), storedSyncedUpTo(t, b), "B saves where the first attempt started")
	assert.Empty(t, storedFullSyncSince(t, query, lockIDOf(t, b)), "B's release removes the marker")
}

func TestFullSyncSince_NextIncrementalDeletesResource(t *testing.T) {
	source, query, a, b, _ := interruptedFullSync(t, false)

	_, err := b.update(context.Background())

	require.NoError(t, err)
	require.Equal(t, []string{t0.Format(time.RFC3339Nano)}, source.historySinceQueries(), "the next sync reads from the first attempt's start")
	assert.Nil(t, query.get("Organization/"+localIDOf(t, a, "Organization", "x")), "and removes X")
	assert.Empty(t, storedFullSyncSince(t, query, lockIDOf(t, b)), "an incremental sync sets no full sync boundary")
}

func TestFullSyncSince_EmptyRetryStillHandsOver(t *testing.T) {
	_, query, _, b, aErr := interruptedFullSync(t, true)

	require.ErrorIs(t, aErr, errGlobalLockLost)
	assert.Equal(t, t0.Format(time.RFC3339Nano), storedSyncedUpTo(t, b), "B applied nothing and still hands over")
	assert.Empty(t, storedFullSyncSince(t, query, lockIDOf(t, b)))
}

func TestFullSyncSince_SetByFirstDataPageOnly(t *testing.T) {
	setDuration(t, &lockRenewInterval, time.Millisecond)
	// Empty first pages (renewals), then X.
	source := newClockedSource(t, t0, "deleted-1", "deleted-2", "x")
	source.deleteOrganization("deleted-1", t0.Add(-time.Hour))
	source.deleteOrganization("deleted-2", t0.Add(-time.Hour))
	source.beforePage = func(int) { time.Sleep(5 * time.Millisecond) }
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, source.server.URL, query)

	_, err := c.update(context.Background())

	require.NoError(t, err)
	markers, withData := sentFullSyncSince(t, query, lockIDOf(t, c))
	firstData := -1
	for i := range markers {
		if withData[i] {
			firstData = i
			break
		}
	}
	require.Positive(t, firstData, "renewals came before the first data page")
	for i := 0; i < firstData; i++ {
		assert.Empty(t, markers[i], "a lock write without data never sets the marker")
	}
	assert.Equal(t, t0.Format(time.RFC3339Nano), markers[firstData], "the first data page sets it to the run's boundary")
}

func TestFullSyncSince_EmptyFirstLoadSavesNothing(t *testing.T) {
	source := newClockedSource(t, t0)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, source.server.URL, query)

	_, err := c.update(context.Background())

	require.NoError(t, err)
	assert.Empty(t, storedSyncedUpTo(t, c), "nothing to hand over, so the next sync is again a full one")
}

func TestFullSyncSince_KeptByReleaseAfterLostResponse(t *testing.T) {
	source := newClockedSource(t, t0, "x")
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, source.server.URL, query)
	query.dropResponseOfNextMatching(isDataTransaction)

	_, err := c.update(context.Background())

	require.Error(t, err)
	id := lockIDOf(t, c)
	holder, _ := storedLockFields(t, query, id)
	assert.Empty(t, holder)
	assert.Equal(t, t0.Format(time.RFC3339Nano), storedFullSyncSince(t, query, id), "the release keeps the marker the lost page set")
}

func TestFullSyncSince_FallbackTime(t *testing.T) {
	source := newClockedSource(t, t0, "x")
	source.noTimestamps = true
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, source.server.URL, query)
	start := time.Now()

	_, err := c.update(context.Background())

	require.NoError(t, err)
	markers, withData := sentFullSyncSince(t, query, lockIDOf(t, c))
	var marker string
	for i := range markers {
		if withData[i] {
			marker = markers[i]
			break
		}
	}
	require.NotEmpty(t, marker, "the first data page sets the marker from the fallback time")
	markerTime, err := time.Parse(time.RFC3339Nano, marker)
	require.NoError(t, err)
	assert.WithinRange(t, markerTime, start.Add(-clockSkewBuffer-time.Second), time.Now())
	saved, err := time.Parse(time.RFC3339Nano, storedSyncedUpTo(t, c))
	require.NoError(t, err)
	assert.True(t, saved.Equal(markerTime), "the hand-over saves the marker")
}
