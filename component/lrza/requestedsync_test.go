package lrza

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startRequestedSyncWorker starts c with short delays, so a requested sync runs at once and retries quickly.
func startRequestedSyncWorker(t *testing.T, c *Component) {
	t.Helper()
	setDuration(t, &syncAfterWriteDelay, time.Millisecond)
	setDuration(t, &lockPollInterval, 5*time.Millisecond)
	setDuration(t, &requestedSyncRetryMin, 20*time.Millisecond)
	setDuration(t, &requestedSyncRetryMax, 40*time.Millisecond)
	require.NoError(t, c.Start())
	t.Cleanup(func() { _ = c.Stop(context.Background()) })
}

// releasesOf counts the lock writes that free the lock: one per finished sync.
func releasesOf(t *testing.T, query *fakeLRZA, id string) int {
	t.Helper()
	releases := 0
	for _, w := range sentLockEntries(t, query, id) {
		if w.holder == "" {
			releases++
		}
	}
	return releases
}

func TestRequestedSync_RetriesFailedSync(t *testing.T) {
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newPagingSource(t, 1).URL, query)
	query.failNextMatching(isTransaction, http.StatusInternalServerError) // the claim
	startRequestedSyncWorker(t, c)

	c.requestSync()

	require.Eventually(t, func() bool { return query.get("Basic/"+syncStateIDOf(t, c)) != nil }, 5*time.Second, time.Millisecond, "the worker retries without a new signal, and that sync completes")
}

func TestRequestedSync_NewerWriteNotCleared(t *testing.T) {
	beforePage, atPageOne, resume := pausingAt(t, 1)
	query := newFakeQueryDirectory(t)
	c := newGlobalLockComponent(t, newGatedPagingSource(t, 2, beforePage).URL, query)
	id := lockIDOf(t, c)
	startRequestedSyncWorker(t, c)

	c.requestSync()
	<-atPageOne // the sync for the first write runs
	c.requestSync()
	resume()

	require.Eventually(t, func() bool { return releasesOf(t, query, id) == 2 }, 5*time.Second, time.Millisecond, "the newer write gets a sync of its own")
	assert.Never(t, func() bool { return releasesOf(t, query, id) > 2 }, 100*time.Millisecond, 5*time.Millisecond)
}
