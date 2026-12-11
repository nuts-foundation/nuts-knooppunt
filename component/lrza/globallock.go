package lrza

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The global lock makes Knooppunt instances that sync the same LRZA into the same query directory take turns: only the
// instance holding it writes sync results there. It is a Basic resource next to the sync-state (see syncstate.go),
// with a fixed id derived from the LRZA base URL. Apart from creating it (see below), it is never written without
// If-Match:
//   - a claim writes the own instance id into it, conditional on the version read just before;
//   - every page transaction of a sync carries a write of the lock, conditional on the version the previous write
//     returned, and changing its sequence, so the database rejects the page if another instance claimed the lock in
//     between (an unchanged write would be suppressed, and checked only when the server reads the resource);
//   - the holder renews its lease with every write: the lock is live until meta.lastUpdated, the server's own clock,
//     plus leaseDuration;
//   - an incremental sync that completes records the sequence of its own claim, so calls that came in before that
//     claim need no sync of their own (see acquireGlobalLock).
//
// A missing or deleted lock is first created free, with a plain PUT, and then claimed like any other. That PUT can't be
// conditional, since If-Match needs an existing version, so one that takes effect late overwrites a lock another
// instance has claimed meanwhile, which then loses it at its next write. That happens when more time passes between an
// instance's read that found no lock and its PUT taking effect (a pause in the instance, or a request held up in the
// query directory) than another instance needs to create and claim the lock, while the lock doesn't exist yet (a new
// query directory, or one that was started over). When the other instance had also written a page of a full sync, the
// boundary it recorded is gone: resources it wrote that were deleted from the LRZA before the next full sync started
// stay in the query directory.
const (
	globalLockCode                       = "sync-lock"
	globalLockHolderExtensionURL         = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-sync-lock-holder"
	globalLockSequenceExtensionURL       = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-sync-lock-sequence"
	globalLockFullSyncSinceExtensionURL  = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-sync-lock-full-sync-since"
	globalLockCompletedClaimExtensionURL = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-sync-lock-completed-claim"
)

var (
	// leaseDuration is how long the other instances wait after the holder's last write before they take the lock
	// over: 2 × pageTimeout. The holder writes the lock with every page with data, and during pages without data at
	// least every lockRenewInterval; the page watchdog ends a sync that goes pageTimeout without a page.
	leaseDuration = 10 * time.Minute
	// lockPollInterval is how often an instance waiting for another instance's sync reads the lock again.
	lockPollInterval = 10 * time.Second
	// lockRenewInterval is how often a sync renews its lease during pages without data, which write nothing else.
	lockRenewInterval = time.Minute
	// releaseTimeout bounds releasing the lock after a failed sync, whose own context may already be done.
	releaseTimeout = 5 * time.Second
	// maxClaimConflicts bounds the claims that fail with a version conflict while the lock keeps the same version,
	// so a claim the server keeps rejecting ends in an error instead of a loop.
	maxClaimConflicts = 3
)

var (
	errMalformedGlobalLock = errors.New("the LRZA global lock in the query directory is malformed")
	errGlobalLockLost      = errors.New("another Knooppunt instance took over the LRZA global lock")
	errCoveredByLaterSync  = errors.New("an LRZA sync that started after this call has completed")
)

// globalLockRecord is the content of the lock resource, plus what the server reports about it.
type globalLockRecord struct {
	// exists is false when the lock is missing (404) or deleted (410).
	exists bool
	// version is the lock's version as last acknowledged by the server.
	version     string
	lastUpdated time.Time
	// holder is the instance id of the instance holding the lock; empty when it is free. One sync at a time runs in an
	// instance (see processLock), so the holder also identifies the sync.
	holder string
	// sequence counts writes, so that every fenced write changes the lock.
	sequence int
	// fullSyncSince is the boundary of a full sync that hasn't finished yet.
	fullSyncSince *time.Time
	// completedClaim is the sequence of the claim of the last incremental sync that completed; 0 before the first.
	// It is always below sequence: the release that records it raises the sequence past the claim.
	completedClaim int
}

// live reports whether another instance has to wait for the holder.
func (r globalLockRecord) live(now time.Time) bool {
	return r.holder != "" && r.lastUpdated.Add(leaseDuration).After(now)
}

// heldGlobalLock is the lock as this sync last saw it acknowledged.
type heldGlobalLock struct {
	id     string
	record globalLockRecord
	// claim is the sequence this sync claimed the lock at.
	claim int
	// lastWrite is the local time of the last acknowledged lock write, for renewing the lease during empty pages.
	lastWrite time.Time
}

// globalLockID is the id of the lock resource, derived from the LRZA base URL (see localID).
func (c *Component) globalLockID() (string, error) {
	_, id, err := localID(c.config.LRZABaseUrl, "Basic", globalLockCode)
	return id, err
}

// newInstanceID identifies this process as a lock holder: readable for operators (the hostname, in Kubernetes the pod
// name) and unique per process (a random suffix).
func newInstanceID() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "knooppunt"
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	return hostname + "-" + hex.EncodeToString(suffix)
}

// readGlobalLock reads the lock. A missing lock (404) or a deleted one (410) is not an error.
func (c *Component) readGlobalLock(ctx context.Context) (globalLockRecord, error) {
	id, err := c.globalLockID()
	if err != nil {
		return globalLockRecord{}, err
	}
	var basic fhir.Basic
	var status int
	err = c.fhirQueryClient.ReadWithContext(ctx, "Basic/"+id, &basic, fhirclient.ResponseStatusCode(&status))
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		return globalLockRecord{}, nil
	case err != nil:
		return globalLockRecord{}, fmt.Errorf("failed to read the LRZA global lock from the query directory: %w", err)
	}
	return globalLockFromBasic(basic)
}

// createFreeGlobalLock creates the lock without a holder, for a lock that is missing or deleted. The PUT isn't
// conditional (see the top of this file).
func (c *Component) createFreeGlobalLock(ctx context.Context, id string) error {
	if err := c.fhirQueryClient.UpdateWithContext(ctx, "Basic/"+id, globalLockRecord{}.toBasic(id), nil); err != nil {
		return fmt.Errorf("failed to create the LRZA global lock in the query directory: %w", err)
	}
	return nil
}

// globalLockFromBasic parses the lock resource: the version and meta.lastUpdated the protocol depends on, and the
// extensions. Each extension occurs at most once and the sequence is required, so an ambiguous lock is an error
// instead of being read in whatever order its extensions come.
func globalLockFromBasic(basic fhir.Basic) (globalLockRecord, error) {
	if basic.Meta == nil || basic.Meta.VersionId == nil || *basic.Meta.VersionId == "" || basic.Meta.LastUpdated == nil {
		return globalLockRecord{}, fmt.Errorf("%w: no version or meta.lastUpdated", errMalformedGlobalLock)
	}
	lastUpdated, err := time.Parse(time.RFC3339Nano, *basic.Meta.LastUpdated)
	if err != nil {
		return globalLockRecord{}, fmt.Errorf("%w: invalid meta.lastUpdated: %w", errMalformedGlobalLock, err)
	}
	record := globalLockRecord{exists: true, version: *basic.Meta.VersionId, lastUpdated: lastUpdated}
	found := map[string]bool{}
	for _, extension := range basic.Extension {
		switch extension.Url {
		case globalLockHolderExtensionURL, globalLockSequenceExtensionURL, globalLockFullSyncSinceExtensionURL, globalLockCompletedClaimExtensionURL:
			if found[extension.Url] {
				return globalLockRecord{}, fmt.Errorf("%w: more than one %s", errMalformedGlobalLock, extension.Url)
			}
			found[extension.Url] = true
		}
		switch extension.Url {
		case globalLockHolderExtensionURL:
			if extension.ValueString == nil || *extension.ValueString == "" {
				return globalLockRecord{}, fmt.Errorf("%w: holder without a value", errMalformedGlobalLock)
			}
			record.holder = *extension.ValueString
		case globalLockSequenceExtensionURL:
			if extension.ValueInteger == nil || *extension.ValueInteger < 0 {
				return globalLockRecord{}, fmt.Errorf("%w: invalid sequence", errMalformedGlobalLock)
			}
			record.sequence = *extension.ValueInteger
		case globalLockFullSyncSinceExtensionURL:
			if extension.ValueInstant == nil {
				return globalLockRecord{}, fmt.Errorf("%w: full sync boundary without a value", errMalformedGlobalLock)
			}
			since, err := time.Parse(time.RFC3339Nano, *extension.ValueInstant)
			if err != nil {
				return globalLockRecord{}, fmt.Errorf("%w: invalid full sync boundary: %w", errMalformedGlobalLock, err)
			}
			record.fullSyncSince = &since
		case globalLockCompletedClaimExtensionURL:
			if extension.ValueInteger == nil || *extension.ValueInteger < 0 {
				return globalLockRecord{}, fmt.Errorf("%w: invalid completed claim", errMalformedGlobalLock)
			}
			record.completedClaim = *extension.ValueInteger
		}
	}
	if !found[globalLockSequenceExtensionURL] {
		return globalLockRecord{}, fmt.Errorf("%w: no sequence", errMalformedGlobalLock)
	}
	// One above would cover every call until the lock changed, and nothing would change it.
	if record.completedClaim != 0 && record.completedClaim >= record.sequence {
		return globalLockRecord{}, fmt.Errorf("%w: completed claim %d not below sequence %d", errMalformedGlobalLock, record.completedClaim, record.sequence)
	}
	return record, nil
}

// toBasic is the lock resource for this record.
func (r globalLockRecord) toBasic(id string) fhir.Basic {
	var extensions []fhir.Extension
	if r.holder != "" {
		extensions = append(extensions, fhir.Extension{Url: globalLockHolderExtensionURL, ValueString: new(r.holder)})
	}
	extensions = append(extensions, fhir.Extension{Url: globalLockSequenceExtensionURL, ValueInteger: new(r.sequence)})
	if r.fullSyncSince != nil {
		extensions = append(extensions, fhir.Extension{Url: globalLockFullSyncSinceExtensionURL, ValueInstant: new(r.fullSyncSince.UTC().Format(time.RFC3339Nano))})
	}
	if r.completedClaim > 0 {
		extensions = append(extensions, fhir.Extension{Url: globalLockCompletedClaimExtensionURL, ValueInteger: new(r.completedClaim)})
	}
	return fhir.Basic{
		Id:   &id,
		Meta: &fhir.Meta{Source: new(syncStateSource)},
		Code: fhir.CodeableConcept{
			Coding: []fhir.Coding{{System: new(syncStateCodeSystem), Code: new(globalLockCode)}},
		},
		Extension: extensions,
	}
}

// globalLockEntry is a transaction entry writing the lock as record, conditional on ifMatch.
func globalLockEntry(id string, record globalLockRecord, ifMatch string) fhir.BundleEntry {
	// Marshalling cannot fail: the resource holds only strings and integers.
	resourceJSON, _ := json.Marshal(record.toBasic(id))
	return fhir.BundleEntry{
		Resource: resourceJSON,
		Request: &fhir.BundleEntryRequest{
			Method:  fhir.HTTPVerbPUT,
			Url:     "Basic/" + id,
			IfMatch: new(ifMatch),
		},
	}
}

func weakETag(version string) string {
	return `W/"` + version + `"`
}

// versionFromETag accepts the forms HAPI uses: a weak ETag (W/"3"), a quoted version ("3") and a bare one (3).
func versionFromETag(etag string) string {
	return strings.Trim(strings.TrimPrefix(etag, "W/"), `"`)
}

// versionFromResponse returns the version a transaction response entry reports for reference: from its etag, from
// the _history part of its location, or from both when they agree. A location of another resource, or an etag and a
// location that disagree, is an error: trusting a wrong version could let a later fenced write succeed against a lock
// another instance has claimed.
func versionFromResponse(response *fhir.BundleEntryResponse, reference string) (string, error) {
	if response == nil {
		return "", errors.New("transaction response entry without a response")
	}
	var fromETag, fromLocation string
	if response.Etag != nil {
		fromETag = versionFromETag(*response.Etag)
	}
	if response.Location != nil && *response.Location != "" {
		location := *response.Location
		prefix, version, found := strings.Cut(location, "/_history/")
		if !found || !(prefix == reference || strings.HasSuffix(prefix, "/"+reference)) {
			return "", fmt.Errorf("transaction response location %q is not a version of %s", location, reference)
		}
		fromLocation = version
	}
	switch {
	case fromETag == "" && fromLocation == "":
		return "", fmt.Errorf("transaction response for %s carries no version", reference)
	case fromETag != "" && fromLocation != "" && fromETag != fromLocation:
		return "", fmt.Errorf("transaction response for %s carries version %q in its etag and %q in its location", reference, fromETag, fromLocation)
	case fromETag != "":
		return fromETag, nil
	default:
		return fromLocation, nil
	}
}

// checkTransactionResponse checks that result answers the transaction sent: its type, and one entry per entry sent.
func checkTransactionResponse(sent, result fhir.Bundle) error {
	if result.Type != fhir.BundleTypeTransactionResponse {
		return fmt.Errorf("query directory answered the transaction with a %s bundle", result.Type.Code())
	}
	if len(result.Entry) != len(sent.Entry) {
		return fmt.Errorf("query directory answered a transaction of %d entries with %d", len(sent.Entry), len(result.Entry))
	}
	return nil
}

// acquireGlobalLock waits until no other instance holds the lock, and claims it. The caller's context bounds the wait.
//
// observed is the lock as the caller read it when it came in. A sync that claims the lock after that read starts after
// the caller, so once one has completed (completedClaim above observed's sequence: every lock write raises it), the
// caller needs no sync of its own and acquireGlobalLock returns errCoveredByLaterSync. That way the calls that come in
// while a sync runs usually share the next one, also across instances. A failed sync records nothing, nor does a full
// sync, which can't see deletions; and a lock started over counts from 0 again. All of these only cost a sync too many.
func (c *Component) acquireGlobalLock(ctx context.Context, observed globalLockRecord) (*heldGlobalLock, error) {
	id, err := c.globalLockID()
	if err != nil {
		return nil, err
	}
	// waitingFor is the holder this call is waiting for, if any, so an error during the wait names it.
	waitingFor := ""
	conflicts, conflictVersion := 0, ""
	var lastConflict error
	// created is set while this call has just created the lock: a server that answers it is missing on the next read
	// ends in an error instead of a loop.
	created := false
	for {
		record, err := c.readGlobalLock(ctx)
		if err != nil {
			if waitingFor != "" {
				return nil, waitingError(waitingFor, err)
			}
			return nil, err
		}
		if !record.exists {
			if created {
				return nil, errors.New("the LRZA global lock is still missing after creating it")
			}
			if err := c.createFreeGlobalLock(ctx, id); err != nil {
				return nil, err
			}
			created = true
			continue
		}
		created = false
		// This instance's own leftover lock (a lost response) is claimed anyway, so the others don't wait out its lease.
		if record.completedClaim > observed.sequence && record.holder != c.instanceID {
			return nil, errCoveredByLaterSync
		}
		if record.holder != c.instanceID && record.live(time.Now()) {
			if waitingFor == "" {
				slog.InfoContext(ctx, "An LRZA sync is running on another Knooppunt instance, waiting for it", slog.String("holder", record.holder))
			}
			waitingFor = record.holder
			if err := sleep(ctx, lockPollInterval); err != nil {
				return nil, waitingError(waitingFor, err)
			}
			continue
		}
		// Checked after the read rather than right after the last conflict, so a sync that completed or claimed the
		// lock meanwhile is seen first.
		if conflicts >= maxClaimConflicts && record.version == conflictVersion {
			return nil, fmt.Errorf("claiming the LRZA global lock kept failing at version %q: %w", record.version, lastConflict)
		}
		next := record
		next.holder = c.instanceID
		next.sequence++
		lock, status, err := c.writeGlobalLockAlone(ctx, id, next, weakETag(record.version))
		if err == nil {
			if record.holder != "" && record.holder != c.instanceID {
				slog.WarnContext(ctx, "Took over the LRZA global lock from a Knooppunt instance that stopped renewing it",
					slog.String("holder", record.holder), slog.Time("lastWritten", record.lastUpdated))
			}
			lock.claim = next.sequence
			return lock, nil
		}
		// A claim carries only the lock, so 409 and 412 mean a version conflict: another instance got there first.
		// Anything else (a lost response included) goes to the caller; a later attempt reclaims an own leftover lock.
		if status != http.StatusConflict && status != http.StatusPreconditionFailed {
			// The claim may have been applied with its response lost (a cancelled request during shutdown, say):
			// release the lock if it turns out to be this claim's, so the other instances don't wait a lease. That
			// gets a context of its own, since ctx may be done.
			releaseCtx, cancelRelease := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
			c.releaseIfStillOwned(releaseCtx, id)
			cancelRelease()
			return nil, fmt.Errorf("failed to claim the LRZA global lock: %w", err)
		}
		if record.version == conflictVersion {
			conflicts++
		} else {
			conflicts, conflictVersion = 1, record.version
		}
		lastConflict = err
		slog.DebugContext(ctx, "Another Knooppunt instance claimed the LRZA global lock first", logging.Error(err))
	}
}

func waitingError(holder string, err error) error {
	return fmt.Errorf("waiting for the LRZA sync running on another Knooppunt instance (%s): %w", holder, err)
}

// writeGlobalLockAlone writes the lock in a transaction of its own, and returns it as held. status is the HTTP status
// of the response, for telling a version conflict from other failures.
func (c *Component) writeGlobalLockAlone(ctx context.Context, id string, next globalLockRecord, ifMatch string) (*heldGlobalLock, int, error) {
	bundle := fhir.Bundle{Type: fhir.BundleTypeTransaction, Entry: []fhir.BundleEntry{globalLockEntry(id, next, ifMatch)}}
	var result fhir.Bundle
	var status int
	if err := c.fhirQueryClient.CreateWithContext(ctx, bundle, &result, fhirclient.AtPath("/"), fhirclient.ResponseStatusCode(&status)); err != nil {
		return nil, status, err
	}
	if err := checkTransactionResponse(bundle, result); err != nil {
		return nil, status, err
	}
	version, err := versionFromResponse(result.Entry[0].Response, "Basic/"+id)
	if err != nil {
		return nil, status, err
	}
	next.exists, next.version = true, version
	return &heldGlobalLock{id: id, record: next, lastWrite: time.Now()}, status, nil
}

// applyLockedTransaction applies entries to the query directory in one transaction, together with a write of the lock
// as next, conditional on the version this sync last saw acknowledged. next must change the lock (a higher sequence):
// only then does the server update the lock's row, so the database rejects the transaction when another instance
// claimed the lock in between. On success, next is the acknowledged lock, and the result holds the responses to
// entries, in order, without the lock's.
func (c *Component) applyLockedTransaction(ctx context.Context, lock *heldGlobalLock, entries []fhir.BundleEntry, next globalLockRecord) ([]fhir.BundleEntry, error) {
	responses, sendErr, err := c.writeLocked(ctx, lock, entries, next)
	if sendErr != nil {
		return nil, c.lostLockOr(ctx, next, sendErr)
	}
	return responses, err
}

// writeLocked is applyLockedTransaction without explaining a failure: sendErr is a failure to apply the transaction,
// err a response that can't be trusted.
func (c *Component) writeLocked(ctx context.Context, lock *heldGlobalLock, entries []fhir.BundleEntry, next globalLockRecord) (responses []fhir.BundleEntry, sendErr, err error) {
	bundle := fhir.Bundle{
		Type:  fhir.BundleTypeTransaction,
		Entry: append(slices.Clone(entries), globalLockEntry(lock.id, next, weakETag(lock.record.version))),
	}
	var result fhir.Bundle
	if err := c.fhirQueryClient.CreateWithContext(ctx, bundle, &result, fhirclient.AtPath("/")); err != nil {
		return nil, err, nil
	}
	if err := checkTransactionResponse(bundle, result); err != nil {
		return nil, nil, err
	}
	version, err := versionFromResponse(result.Entry[len(entries)].Response, "Basic/"+lock.id)
	if err != nil {
		return nil, nil, err
	}
	next.exists, next.version = true, version
	lock.record = next
	lock.lastWrite = time.Now()
	return result.Entry[:len(entries)], nil, nil
}

// renewGlobalLockIfDue renews the lease after a page without data, when lockRenewInterval has passed since the last
// lock write. A page with data renews it anyway.
func (c *Component) renewGlobalLockIfDue(ctx context.Context, lock *heldGlobalLock) error {
	if time.Since(lock.lastWrite) < lockRenewInterval {
		return nil
	}
	next := lock.record
	next.sequence++
	if _, err := c.applyLockedTransaction(ctx, lock, nil, next); err != nil {
		return fmt.Errorf("failed to renew the LRZA global lock: %w", err)
	}
	return nil
}

// releaseGlobalLockBestEffort frees the lock after a failed sync, within releaseTimeout of a context of its own, since
// the sync's may be done. It writes the last acknowledged body without a holder. If that fails because a response of
// this sync's own write was lost (the lock still carries this instance as holder), it releases from the body read
// instead, in what is left of releaseTimeout; a free lock, or one of another holder, is left alone. When all of this
// fails, the lease expires.
func (c *Component) releaseGlobalLockBestEffort(ctx context.Context, lock *heldGlobalLock) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	next := lock.record
	next.holder = ""
	next.sequence++
	_, sendErr, err := c.writeLocked(ctx, lock, nil, next)
	if sendErr == nil && err == nil {
		return
	}
	c.releaseIfStillOwned(ctx, lock.id)
}

// releaseIfStillOwned reads the lock and, when it still carries this instance as holder (a response of its own write
// was lost), releases it from the body read: clearing only the holder and raising the sequence. A free lock, or one of
// another holder, is left alone. When it fails, the lease expires.
func (c *Component) releaseIfStillOwned(ctx context.Context, id string) {
	current, err := c.readGlobalLock(ctx)
	if err != nil || !current.exists || current.holder != c.instanceID {
		return
	}
	next := current
	next.holder = ""
	next.sequence++
	if _, sendErr, err := c.writeLocked(ctx, &heldGlobalLock{id: id, record: current}, nil, next); sendErr != nil || err != nil {
		slog.WarnContext(ctx, "Failed to release the LRZA global lock; it expires on its own", logging.Error(errors.Join(sendErr, err)))
	}
}

// lostLockOr explains a failed transaction that would have written the lock as next: when the lock carries neither
// this instance as holder nor next itself (this transaction applied, with its response lost, as after the release),
// another instance took the lock over. Otherwise err stands; the status code can't tell, because HAPI also answers 409
// when a delete would break a reference.
func (c *Component) lostLockOr(ctx context.Context, next globalLockRecord, err error) error {
	current, readErr := c.readGlobalLock(ctx)
	if readErr != nil {
		return err
	}
	appliedWithLostResponse := current.holder == next.holder && current.sequence == next.sequence
	if current.holder != c.instanceID && !appliedWithLostResponse {
		return fmt.Errorf("%w: %w", errGlobalLockLost, err)
	}
	return err
}
