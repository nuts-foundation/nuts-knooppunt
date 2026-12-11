package lrza

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSyncState(t *testing.T) {
	// newComponent creates a component syncing source into query, as after a (re)start: nothing in memory.
	newComponent := func(t *testing.T, source, query *fakeLRZA) *Component {
		return newTestComponent(t, source, func(config *Config) {
			config.QueryBaseUrl = query.server.URL
		})
	}
	syncOK := func(t *testing.T, c *Component) {
		t.Helper()
		_, err := c.update(t.Context())
		require.NoError(t, err)
	}
	storedSyncedUpTo := func(t *testing.T, c *Component, query *fakeLRZA) string {
		t.Helper()
		id, err := c.syncStateID()
		require.NoError(t, err)
		stored := query.get("Basic/" + id)
		require.NotNil(t, stored, "no sync state in the query directory")
		extensions, _ := stored["extension"].([]any)
		require.Len(t, extensions, 1)
		extension := extensions[0].(map[string]any)
		assert.Equal(t, syncStateExtensionURL, extension["url"])
		meta, _ := stored["meta"].(map[string]any)
		assert.Equal(t, syncStateSource, meta["source"])
		return extension["valueInstant"].(string)
	}
	// fullReads and historyReads count the full searches and incremental _history reads of the LRZA.
	fullReads := func(source *fakeLRZA) int {
		return len(source.requestsTo(http.MethodGet, "/Organization"))
	}
	historyReads := func(source *fakeLRZA) int {
		return len(source.requestsTo(http.MethodGet, "/Organization/_history"))
	}

	t.Run("a successful sync saves its time", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)

		syncOK(t, c)

		assert.NotEmpty(t, storedSyncedUpTo(t, c, query))
	})
	t.Run("a sync without changes keeps the saved time, without a new version", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)
		syncOK(t, c)
		saved := storedSyncedUpTo(t, c, query)
		id, err := c.syncStateID()
		require.NoError(t, err)
		version := query.get("Basic/" + id).VersionID()
		// The fake's _history returns its current resources, so an empty fake has no changes.
		source.mux.Lock()
		source.resources = map[string]resource{}
		source.mux.Unlock()

		syncOK(t, c)

		require.Equal(t, 1, historyReads(source))
		assert.Equal(t, saved, storedSyncedUpTo(t, c, query))
		assert.Equal(t, version, query.get("Basic/"+id).VersionID())
	})
	t.Run("after a restart, the first sync is incremental from the saved time", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		first := newComponent(t, source, query)
		syncOK(t, first)
		require.Equal(t, 1, fullReads(source))
		saved := storedSyncedUpTo(t, first, query)

		restarted := newComponent(t, source, query)
		syncOK(t, restarted)

		assert.Equal(t, 1, fullReads(source), "no second full sync")
		require.Equal(t, 1, historyReads(source))
		since := source.requestsTo(http.MethodGet, "/Organization/_history")[0].query.Get("_since")
		assert.Equal(t, saved, since)
	})
	t.Run("a failed sync keeps the last successful time, also across a restart", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)
		syncOK(t, c)
		lastSuccess := storedSyncedUpTo(t, c, query)

		// The query directory rejects the first page's transaction.
		query.failNextMatching(isDataTransaction, http.StatusInternalServerError)
		_, err := c.update(t.Context())
		require.Error(t, err)

		assert.Equal(t, lastSuccess, storedSyncedUpTo(t, c, query))
		restarted := newComponent(t, source, query)
		since, _, err := restarted.loadSyncedUpTo(t.Context())
		require.NoError(t, err)
		assert.Equal(t, lastSuccess, since.Format(time.RFC3339Nano))
	})
	t.Run("failing to save the time fails the sync", func(t *testing.T) {
		// One Organization: one page, then the transaction that saves the time and releases the lock.
		source, query := newFakeLRZA(t, testDirectory()[0]), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)
		stateID, err := c.syncStateID()
		require.NoError(t, err)
		query.failNextMatching(isTransactionWith("Basic/"+stateID), http.StatusInternalServerError)

		report, err := c.update(t.Context())

		require.ErrorContains(t, err, "failed to write LRZA synced-up-to time")
		assert.Equal(t, 1, report.CountCreated, "the applied page is still reported")
		assert.Nil(t, query.get("Basic/"+stateID))
	})
	t.Run("an invalid saved time fails the sync, instead of a full sync that would miss deletions", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)
		syncOK(t, c)
		id, err := c.syncStateID()
		require.NoError(t, err)
		stored := query.get("Basic/" + id)
		stored["extension"] = []any{map[string]any{"url": syncStateExtensionURL, "valueInstant": "not a time"}}
		query.mux.Lock()
		query.put(stored)
		query.mux.Unlock()

		_, err = c.update(t.Context())

		require.ErrorContains(t, err, "invalid LRZA synced-up-to time")
		assert.Equal(t, 1, fullReads(source), "no second full sync")
		assert.Zero(t, historyReads(source))
	})
	t.Run("without a query directory, the sync fails before reading the LRZA", func(t *testing.T) {
		source := newFakeLRZA(t, testDirectory()...)
		c := newTestComponent(t, source)

		_, err := c.update(t.Context())

		require.ErrorContains(t, err, "LRZA sync needs a query directory")
		assert.Zero(t, fullReads(source)+historyReads(source))
	})
	t.Run("failing to read the saved time fails the sync before reading the LRZA", func(t *testing.T) {
		source, query := newFakeLRZA(t, testDirectory()...), newFakeQueryDirectory(t)
		c := newComponent(t, source, query)
		stateID, err := c.syncStateID()
		require.NoError(t, err)
		query.failNextMatching(func(r recordedRequest) bool {
			return r.method == http.MethodGet && r.path == "/Basic/"+stateID
		}, http.StatusInternalServerError)

		_, err = c.update(t.Context())

		require.Error(t, err)
		assert.Zero(t, fullReads(source)+historyReads(source))
		// The next sync reads the saved time again and goes ahead.
		syncOK(t, c)
		assert.Equal(t, 1, fullReads(source))
	})
}
