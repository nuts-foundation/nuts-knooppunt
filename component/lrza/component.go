// Package lrza implements a synchronization client for a single trusted mCSD Directory (the LRZA -
// Landelijk Register Zorgaanbieders, the government-controlled registry of care providers).
//
// Unlike the mcsd component - which discovers peer directories and applies anti-spoofing validation
// to their contents - lrza syncs from one directory that is trusted wholesale. There is therefore no
// discovery phase and no per-resource validation: every resource the source returns is imported into
// the local query directory as-is, under ids derived from the source's (see localID). The first sync reads the current resources via a full search; once
// a timestamp has been recorded, later syncs read changes incrementally via _history with _since
// (which also propagates deletions). Each page of each resource type's feed is deduplicated to one
// entry per resource (a resource's versions can be split across pages, so dedup state spans the whole
// feed) and applied to the query directory as its own FHIR transaction, so memory use and FHIR
// transaction size are both bounded by the page size rather than by the size of the source directory.
//
// Several instances can sync the same LRZA into the same query directory: a lock in the query directory makes them
// take turns (see globallock.go).
//
// The package also implements the write path to the LRZA: a proxy through which tenants register their
// own addressing resources (see registration.go).
package lrza

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/google/uuid"
	"github.com/nuts-foundation/nuts-knooppunt/api"
	"github.com/nuts-foundation/nuts-knooppunt/component"
	"github.com/nuts-foundation/nuts-knooppunt/component/tracing"
	"github.com/nuts-foundation/nuts-knooppunt/lib/coding"
	libfhir "github.com/nuts-foundation/nuts-knooppunt/lib/fhirutil"
	"github.com/nuts-foundation/nuts-knooppunt/lib/httpauth"
	"github.com/nuts-foundation/nuts-knooppunt/lib/httpclient"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"github.com/nuts-foundation/nuts-knooppunt/lib/tlsutil"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
	"golang.org/x/sync/semaphore"
)

var _ component.Lifecycle = &Component{}

// resourceTypes are the resource types synced from the trusted directory, in the NL-GF-recommended
// initial-load order (Organization -> Location -> HealthcareService -> Endpoint ->
// OrganizationAffiliation). Not configurable: the LRZA is a trusted national directory synced under a
// fixed specification, not a peer directory where an operator might reasonably want to narrow scope.
var resourceTypes = []string{"Organization", "Location", "HealthcareService", "Endpoint", "OrganizationAffiliation"}

// searchPageSize is a fixed FHIR search result page size, so behavior is deterministic across FHIR
// servers rather than relying on (widely varying) server defaults. Each page doubles as the FHIR
// transaction applied to the query directory (see syncResourceTypes), so this also bounds memory use
// and transaction size - there's no separate "batch size" to keep in sync with it. Splitting the sync
// into one transaction per page is safe because the query directory accepts resources whose references
// don't resolve yet (hapi.fhir.enforce_referential_integrity_on_write: false, per
// https://minvws.github.io/generiekefuncties-docs/en/csd.html) - a resource in one page's transaction
// may reference a resource that only lands in a later one. That relies on references staying literal
// (see appendTransactionEntry), and on the query directory creating a placeholder for a missing target
// (hapi.fhir.auto_create_placeholder_reference_targets: true): HAPI only indexes a reference whose
// target exists, so without one _include and chained search miss the link even after the target lands.
const searchPageSize = 100

// maxPagesPerResourceType bounds the pages read from one resource type's feed in a single sync. It is a
// guard against a server that keeps returning a next link, not a size limit, so it must stay far above
// the size of the LRZA: at searchPageSize 100 it allows 1,000,000 resources per type in a full sync, or
// as many history entries (versions, not resources) in an incremental one. Without it, Paginate's default
// of 100 iterations made the sync fail on every run for any type with more than 9,900 resources.
// CAPACITY.md estimates the largest type at about 3,000 pages.
var maxPagesPerResourceType = 10_000

// clockSkewBuffer is subtracted from local time when a Bundle's meta.lastUpdated is not available,
// to account for clock differences between this client and the FHIR server.
var clockSkewBuffer = 2 * time.Second

func DefaultConfig() Config {
	return Config{
		Enabled: true,
		Registration: RegistrationConfig{
			URAAssignerKVK: coding.DefaultURAAssignerKVK,
		},
	}
}

type Config struct {
	// Enabled turns on GF Addressing: the LRZA sync client and registration proxy. Defaults to true.
	Enabled bool `koanf:"enabled"`
	// LRZABaseUrl is the base URL of the trusted source directory (the LRZA) to sync from.
	LRZABaseUrl string `koanf:"lrzabaseurl"`
	// QueryBaseUrl is the base URL of the local mCSD query directory that synced resources are
	// written into.
	QueryBaseUrl string `koanf:"querybaseurl"`
	// Auth optionally configures OAuth2 client-credentials authentication against the source.
	Auth httpauth.OAuth2Config `koanf:"auth"`
	// Config carries the optional mTLS client-certificate settings for the source connection
	// (tlscertfile/tlskeyfile/tlskeypassword/tlscafile). The national LRZA environment requires a
	// client certificate; the local query directory connection does not use these.
	tlsutil.Config `koanf:",squash"`
	// Registration configures the write path: registering and updating tenants' addressing
	// resources in the LRZA (see registration.go).
	Registration RegistrationConfig `koanf:"registration"`
}

// RegistrationConfig configures the LRZA registration proxy, through which tenants register their
// addressing resources in the LRZA. It is served whenever the LRZA component is configured, and uses
// the same base URL, mTLS certificate and OAuth2 settings as the sync client: the LRZA authorizes the
// certificate (the IT vendor), not the tenant.
type RegistrationConfig struct {
	// URAAssignerKVK is the KvK number of the authority that issues URA numbers (CIBG). It is written
	// to assigner.identifier.value of every URA identifier, since the CustodianAssignedIdentifier
	// profile requires each identifier to name the party that assigned it:
	// https://build.fhir.org/ig/minvws/generiekefuncties-docs/branches/1.0.0/en/StructureDefinition-nl-gf-custodianassignedidentifier.html
	// Not to be confused with the KvK number of this Knooppunt's operator (the IT vendor), which care
	// providers name in the mandate (OrganizationAffiliation) they grant it.
	URAAssignerKVK string `koanf:"uraassignerkvk"`
	// Signing holds the signing certificate and key per tenant, keyed by the tenant's URA. When a
	// tenant has one, every write is followed by a signed Provenance (see provenance.go).
	Signing map[string]SigningConfig `koanf:"signing"`
}

// SigningConfig is a tenant's signing certificate and private key: a PEM certificate (leaf first,
// then any intermediates, which go into the signature's x5c) and PEM key, or a PKCS#12 file holding
// both. For production, a PKIoverheid certificate of the care provider.
type SigningConfig struct {
	// CertFile is the PEM certificate file, or a .p12/.pfx file with certificate and key.
	CertFile string `koanf:"certfile"`
	// KeyFile is the PEM private key file (not used for a .p12/.pfx file).
	KeyFile string `koanf:"keyfile"`
	// KeyPassword decrypts a .p12/.pfx file.
	KeyPassword string `koanf:"keypassword"`
}

// UpdateReport summarizes the outcome of a single sync cycle.
type UpdateReport struct {
	// Covered is set when this call ran no sync of its own, because a sync that started after it completed meanwhile
	// (see acquireGlobalLock). The counts are then empty.
	Covered      bool     `json:"covered"`
	CountCreated int      `json:"created"`
	CountUpdated int      `json:"updated"`
	CountDeleted int      `json:"deleted"`
	Warnings     []string `json:"warnings"`
	Errors       []string `json:"errors"`
}

// Component syncs a single trusted mCSD Directory into the local query directory.
type Component struct {
	config          Config
	fhirLRZAClient  fhirclient.Client
	fhirQueryClient fhirclient.Client

	// processLock lets one sync run at a time within this process; the global lock in the query directory (see
	// globallock.go) does the same across instances. A sync holds processLock until it has released the global lock,
	// which is what Stop waits for. It is a semaphore of weight 1 rather than a sync.Mutex, because waiting for it
	// can be given up when the caller's context ends (see update).
	processLock *semaphore.Weighted

	// instanceID identifies this process as a holder of the global lock (see globallock.go).
	instanceID string

	// registrar serves the /lrza/fhir write operations.
	registrar *registrar
	// syncRequests carries requests for a sync after a write. It has capacity 1, so a burst of
	// writes collapses into a single pending sync (see requestSync).
	syncRequests chan struct{}
	// syncDone closes when the sync-after-write worker has stopped; nil before Start.
	syncDone chan struct{}

	// lifecycle ends when the component stops. Every sync, also one started through /lrza/update, ends when either
	// its caller's context or lifecycle does.
	lifecycle     context.Context
	stopLifecycle context.CancelFunc
}

// syncAfterWriteDelay is how long a sync after a write waits before it runs, so that a burst of writes
// (an EHR registering a Location, its Endpoint and the link between them, say) leads to one sync of
// the query directory rather than one per write.
var syncAfterWriteDelay = 5 * time.Second

// requestedSyncRetryMin and requestedSyncRetryMax bound the backoff between attempts of a sync after a write that
// failed: the first retry waits requestedSyncRetryMin, every next one twice as long, up to requestedSyncRetryMax.
var (
	requestedSyncRetryMin = 30 * time.Second
	requestedSyncRetryMax = 5 * time.Minute
)

// syncTimeout bounds one sync cycle, full or incremental. It is a guard against a sync that never ends (a
// server that keeps returning a next link, say), not a size limit, so it must stay well above the duration
// of a full sync: CAPACITY.md estimates 1.5 to 2.5 hours for the LRZA. A sync that stops making progress is
// caught much earlier, by pageTimeout.
var syncTimeout = 6 * time.Hour

// pageTimeout bounds the time between two processed pages: fetching a page from the LRZA and applying it
// to the query directory. Each of those is one request bounded by httpclient.DefaultRequestTimeout, so this
// leaves room for both to take their full time.
var pageTimeout = 5 * time.Minute

// stopGracePeriod bounds how long Stop waits for running syncs to release the global lock. Stop gets a context that is
// already done (see cmd/start.go), so it waits on a timer of its own.
var stopGracePeriod = 5 * time.Second

var (
	errSyncTimeout      = errors.New("LRZA sync took longer than its timeout")
	errPageTimeout      = errors.New("LRZA sync made no progress within the page timeout")
	errComponentStopped = errors.New("the LRZA component is stopping")
)

// syncRun holds the state of a single sync cycle, threaded through each step (fetch -> build -> apply
// -> record) so the steps take one argument instead of a growing parameter list. The search
// configuration is set when the run is created; the remaining fields are filled as the run
// progresses.
type syncRun struct {
	// configuration, set at construction
	queryStart   time.Time
	searchParams url.Values
	// pageDone, if set, is called after each page has been applied to the query directory (see update).
	pageDone func()

	// lock is the global lock this run holds; every page transaction is fenced with it.
	lock *heldGlobalLock
	// syncStateVersion is the sync-state's version when the run started (empty when there was none); the save is
	// conditional on it.
	syncStateVersion string

	// working state, filled as the run progresses
	// sourceLastUpdated is the source server's meta.lastUpdated from the first resource type's search
	// set (the server's own clock), recorded as the next _since timestamp. Nil if the server didn't
	// report one, in which case syncedUpToTime falls back to the local query start time.
	sourceLastUpdated *string
	tx                fhir.Bundle // transaction bundle applied to the query directory
	report            UpdateReport
}

func New(config Config) (*Component, error) {
	if config.LRZABaseUrl == "" {
		return nil, fmt.Errorf("lrza.lrzabaseurl must be configured when LRZA component is enabled (or set lrza.enabled to false)")
	}
	sourceBaseURL, err := url.Parse(config.LRZABaseUrl)
	if err != nil {
		return nil, fmt.Errorf("invalid LRZA source FHIR base URL (url=%s): %w", config.LRZABaseUrl, err)
	}

	sourceHTTPClient, err := newSourceHTTPClient(config)
	if err != nil {
		return nil, err
	}

	queryBaseURL, err := url.Parse(config.QueryBaseUrl)
	if err != nil {
		return nil, fmt.Errorf("invalid LRZA query directory FHIR base URL (url=%s): %w", config.QueryBaseUrl, err)
	}

	lifecycle, stopLifecycle := context.WithCancel(context.Background())
	result := &Component{
		lifecycle:       lifecycle,
		stopLifecycle:   stopLifecycle,
		config:          config,
		fhirLRZAClient:  fhirclient.New(sourceBaseURL, sourceHTTPClient, &fhirclient.Config{UsePostSearch: false}),
		fhirQueryClient: fhirclient.New(queryBaseURL, newQueryHTTPClient(), &fhirclient.Config{UsePostSearch: false}),
		processLock:     semaphore.NewWeighted(1),
		syncRequests:    make(chan struct{}, 1),
		instanceID:      newInstanceID(),
	}
	// The write path shares the sync client's HTTP client: same mTLS certificate, tracing and OAuth2,
	// and the same retry transport, whose rule is method-aware (see retryTransport).
	result.registrar, err = newRegistrar(config.Registration, config.LRZABaseUrl, result.fhirLRZAClient, result.requestSync)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// maxConnsPerHost bounds the connections to one host. The sync is sequential, so this is mostly for the
// registration path, where every EHR request makes its own calls: beyond the limit, a request waits for
// a free connection (or for its context to end) instead of opening yet another one to the LRZA.
const maxConnsPerHost = 8

// newTransport returns the base transport for the clients to the LRZA and the query directory: the
// shared one from httpclient.NewTransport, with at most maxConnsPerHost connections to one host.
// tlsConfig carries the mTLS client certificate; nil means the default TLS settings.
//
// The timeouts of httpclient suit the sync as they are: DefaultResponseHeaderTimeout (30 s) leaves room
// for the query directory applying a transaction of searchPageSize entries, and DefaultRequestTimeout
// (2 minutes) for several slow attempts on top of retryTransport's own backoff of up to about 31 s.
func newTransport(tlsConfig *tls.Config) *http.Transport {
	transport := httpclient.NewTransport(tlsConfig)
	transport.MaxConnsPerHost = maxConnsPerHost
	return transport
}

// newQueryHTTPClient builds the HTTP client used to talk to the query directory: the base transport with
// timeouts (see newTransport) and OpenTelemetry tracing. It doesn't retry: a failed page fails the sync,
// and the next sync applies it again.
func newQueryHTTPClient() *http.Client {
	return httpclient.New(tracing.WrapTransport(newTransport(nil)))
}

// newSourceHTTPClient builds the HTTP client used to talk to the trusted source directory. It layers,
// from the bottom up: a transport with timeouts for every phase of an attempt (see newTransport), with
// the mTLS client certificate when one is configured (required by the national LRZA environment), then
// OpenTelemetry tracing, then retrying of transient failures (see retryTransport), then optional OAuth2
// client-credentials. The same base transport - including mTLS and retrying - is reused for OAuth2 token
// requests. The client bounds each request, retries included, by httpclient.DefaultRequestTimeout.
func newSourceHTTPClient(config Config) (*http.Client, error) {
	var tlsConfig *tls.Config
	if config.TLSCertFile != "" {
		var err error
		tlsConfig, err = tlsutil.CreateTLSConfig(config.Config)
		if err != nil {
			return nil, fmt.Errorf("LRZA mTLS is configured but failed to load: %w", err)
		}
	}

	tracedTransport := tracing.WrapTransport(newTransport(tlsConfig))
	retryingTransport := wrapRetryTransport(tracedTransport)

	// The current implementation in the iRealisatie proeftuin does not use oAuth delegation, this is therefore untested
	if config.Auth.IsConfigured() {
		// The client gets the timeout and redirect policy of httpclient.New (see NewOAuth2HTTPClient).
		return httpauth.NewOAuth2HTTPClient(config.Auth, retryingTransport)
	}
	return httpclient.New(retryingTransport), nil
}

func (c *Component) Start() error {
	slog.Info("Starting LRZA sync component",
		logging.FHIRServer(c.config.LRZABaseUrl),
		slog.Any("resourceTypes", resourceTypes))

	c.syncDone = make(chan struct{})
	go c.runRequestedSyncs(c.lifecycle)
	return nil
}

// Stop ends a running sync and waits, up to stopGracePeriod, for it to release the global lock, so another instance can
// take over at once. A sync that doesn't release in time leaves the lock to expire.
func (c *Component) Stop(_ context.Context) error {
	c.stopLifecycle()
	ctx, cancel := context.WithTimeout(context.Background(), stopGracePeriod)
	defer cancel()
	// A running sync holds processLock until it has released the global lock, so getting processLock means it is done.
	if err := c.processLock.Acquire(ctx, 1); err != nil {
		slog.Warn("LRZA sync didn't stop within the grace period; its global lock expires on its own", slog.Duration("gracePeriod", stopGracePeriod))
		return nil
	}
	c.processLock.Release(1)
	if c.syncDone == nil {
		return nil // never started
	}
	select {
	case <-c.syncDone:
	case <-ctx.Done():
		slog.Warn("LRZA sync-after-write worker didn't stop within the grace period", slog.Duration("gracePeriod", stopGracePeriod))
	}
	return nil
}

// requestSync asks for a sync of the query directory after a write, without waiting for it. It does
// nothing without a query directory. If a sync is already pending the request is dropped: that
// pending sync picks up this write too.
func (c *Component) requestSync() {
	if c.config.QueryBaseUrl == "" {
		return
	}
	select {
	case c.syncRequests <- struct{}{}:
	default:
	}
}

// runRequestedSyncs runs a sync for requests on syncRequests until ctx is cancelled. Each sync waits
// syncAfterWriteDelay first, so the writes of a burst are picked up by one sync; a write that comes in
// while a sync runs schedules exactly one more. update holds processLock, so these serialize with syncs
// triggered through /lrza/update.
func (c *Component) runRequestedSyncs(ctx context.Context) {
	defer close(c.syncDone)
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.syncRequests:
		}
		if err := sleep(ctx, syncAfterWriteDelay); err != nil {
			return
		}
		// A request that arrived during the delay is covered by this sync.
		select {
		case <-c.syncRequests:
		default:
		}
		if !c.handleRequestedSync(ctx) {
			return
		}
	}
}

// handleRequestedSync runs a sync after a write, and retries a failed one with a growing backoff until it succeeds or
// ctx ends. It returns false when ctx ended. A write that comes in meanwhile signals syncRequests again.
func (c *Component) handleRequestedSync(ctx context.Context) bool {
	backoff := requestedSyncRetryMin
	for {
		_, err := c.update(ctx)
		if err == nil {
			return true
		}
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "LRZA sync after write failed, retrying", logging.Error(err))
		}
		if err := sleep(ctx, backoff); err != nil {
			return false
		}
		backoff = min(2*backoff, requestedSyncRetryMax)
	}
}

// RegisterHttpHandlers registers no routes: /lrza/update is served through the generated
// OpenAPI strict server, wired up in strictAPIServer.RegisterHttpHandlers in package cmd.
func (c *Component) RegisterHttpHandlers(_, _ *http.ServeMux) {
}

func (c *Component) TriggerLrzaSync(ctx context.Context, _ api.TriggerLrzaSyncRequestObject) (api.TriggerLrzaSyncResponseObject, error) {
	report, err := c.update(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "LRZA update failed", logging.Error(err))
		return api.TriggerLrzaSync500JSONResponse{Error: new("Failed to update LRZA: " + err.Error())}, nil
	}
	if report.Covered {
		return api.TriggerLrzaSync200JSONResponse{Status: api.Covered}, nil
	}
	return api.TriggerLrzaSync200JSONResponse(api.DirectoryUpdateReport{
		Status:   api.Completed,
		Created:  new(report.CountCreated),
		Updated:  new(report.CountUpdated),
		Deleted:  new(report.CountDeleted),
		Warnings: new(report.Warnings),
		Errors:   new(report.Errors),
	}), nil
}

// update runs one sync cycle under the global lock (see globallock.go): streams the trusted source's history page by
// page, applying each page as its own transaction to the query directory, and records the timestamp for the next
// incremental sync once everything has been applied successfully. It waits for a sync running in this process or on
// another instance first, and runs none of its own when a sync that started after this call completed meanwhile.
//
// Only one sync runs at a time, also across instances, and a sync that stops making progress must not block every
// later one. The comments below walk through how update makes sure of both.
func (c *Component) update(ctx context.Context) (report UpdateReport, err error) {
	// End the sync when the component stops, also when its caller (a request to /lrza/update) is still waiting.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopOnShutdown := context.AfterFunc(c.lifecycle, func() { cancel(errComponentStopped) })
	defer stopOnShutdown()
	defer func() {
		if err != nil && errors.Is(context.Cause(ctx), errComponentStopped) && !errors.Is(err, errComponentStopped) {
			err = fmt.Errorf("%w: %w", errComponentStopped, err)
		}
	}()

	if c.config.QueryBaseUrl == "" {
		return UpdateReport{Warnings: []string{}, Errors: []string{}}, errors.New("LRZA sync needs a query directory (lrza.querybaseurl)")
	}
	// Read before waiting, so a sync that claims the lock later is known to have started after this call.
	observed, err := c.readGlobalLock(ctx)
	if err != nil {
		return UpdateReport{Warnings: []string{}, Errors: []string{}}, err
	}

	// Wait for a running sync in this process to finish, but no longer than the caller is willing to: a request to
	// /lrza/update gives up when its client does, and the sync after a write when the component stops.
	if err := c.processLock.Acquire(ctx, 1); err != nil {
		return UpdateReport{}, fmt.Errorf("waiting for a running LRZA sync: %w", err)
	}
	defer c.processLock.Release(1)
	// Once the component stops, no sync starts. Checked while holding processLock, so Stop waits for every sync that
	// got past this check.
	if c.lifecycle.Err() != nil {
		return UpdateReport{Warnings: []string{}, Errors: []string{}}, errComponentStopped
	}

	// Then wait for a sync on another instance, and claim the lock.
	lock, err := c.acquireGlobalLock(ctx, observed)
	if errors.Is(err, errCoveredByLaterSync) {
		return UpdateReport{Covered: true, Warnings: []string{}, Errors: []string{}}, nil
	}
	if err != nil {
		return UpdateReport{Warnings: []string{}, Errors: []string{}}, err
	}
	return c.syncHolding(ctx, lock)
}

// syncHolding runs one sync cycle while holding lock, and releases it.
func (c *Component) syncHolding(ctx context.Context, lock *heldGlobalLock) (UpdateReport, error) {
	// Give up on a sync that takes too long altogether, or that stops making progress. The timers start only now,
	// so waiting for another instance's sync doesn't count. Two timers can cancel the sync's context, each with its
	// own cause, so the error says which limit was hit:
	//   - deadline fires once, syncTimeout after the start;
	//   - watchdog fires pageTimeout after the last processed page. Every page resets it (see run.pageDone below),
	//     so it only fires when no page completes for that long.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	deadline := time.AfterFunc(syncTimeout, func() { cancel(fmt.Errorf("%w (%s)", errSyncTimeout, syncTimeout)) })
	defer deadline.Stop()
	watchdog := time.AfterFunc(pageTimeout, func() { cancel(fmt.Errorf("%w (%s)", errPageTimeout, pageTimeout)) })
	defer watchdog.Stop()
	// A sync that doesn't get to release the lock in its final transaction releases it on the way out.
	released := false
	defer func() {
		if !released {
			c.releaseGlobalLockBestEffort(ctx, lock)
		}
	}()

	// Read on every sync rather than kept in memory: the query directory holds the only copy. Read after the claim,
	// so no other instance can change it until the sync is done.
	since, syncStateVersion, err := c.loadSyncedUpTo(ctx)
	if err != nil {
		return UpdateReport{Warnings: []string{}, Errors: []string{}}, err
	}

	run := c.newSyncRun(since)
	run.lock = lock
	run.syncStateVersion = syncStateVersion
	run.pageDone = func() { watchdog.Reset(pageTimeout) }
	slog.InfoContext(ctx, "Updating from central LRZA directory",
		slog.Bool("incremental", run.incremental()))

	if err := c.syncResourceTypes(ctx, run); err != nil {
		// When the context was cancelled, the cause says why: one of the timers above, or the caller.
		if cause := context.Cause(ctx); cause != nil {
			err = fmt.Errorf("%w: %w", cause, err)
		}
		// Return progress tallied by already-applied pages rather than discarding it, and skip saving the
		// synced-up-to time so the next sync retries the whole window from the old one instead of skipping past
		// what never got applied. Safe to retry: every write is a PUT or DELETE by an id derived from the source's,
		// so re-applying already-applied pages is a no-op.
		return run.finalizedReport(), err
	}
	if err := c.finishSync(ctx, run); err != nil {
		return run.finalizedReport(), err
	}
	released = true
	return run.finalizedReport(), nil
}

// finishSync releases the lock and saves the synced-up-to time, in one transaction:
//   - an incremental sync saves its own start, and only after it applied changes. That keeps the sync-state's
//     history to real updates: after a sync without changes the old time is still correct. It also records its claim
//     as the last completed one (see acquireGlobalLock).
//   - a full sync saves the boundary recorded by the first page with data (run.lock's fullSyncSince), which is an
//     interrupted earlier attempt's when there was one, and removes it from the lock. It does so also when it applied
//     nothing itself: that attempt may have written resources that have been deleted since, and a full sync never
//     sees a deletion, so the next incremental sync must read from that boundary. Without a boundary (no data at all),
//     nothing is saved and the next sync is again a full one.
//
// A failed save is an error, so a save that keeps failing (and so keeps every sync a full sync) gets noticed.
func (c *Component) finishSync(ctx context.Context, run *syncRun) error {
	next := run.lock.record
	next.holder = ""
	next.sequence++
	var saveAt *time.Time
	if run.incremental() {
		next.completedClaim = run.lock.claim
		if run.report.CountCreated+run.report.CountUpdated+run.report.CountDeleted > 0 {
			boundary := c.syncedUpToTime(ctx, run)
			saveAt = &boundary
		}
	} else {
		saveAt, next.fullSyncSince = next.fullSyncSince, nil
	}
	var entries []fhir.BundleEntry
	if saveAt != nil {
		entry, err := c.syncStateEntry(*saveAt, weakETagOrEmpty(run.syncStateVersion))
		if err != nil {
			return err
		}
		entries = append(entries, entry)
	}
	if _, err := c.applyLockedTransaction(ctx, run.lock, entries, next); err != nil {
		if saveAt != nil {
			return fmt.Errorf("failed to write LRZA synced-up-to time to query directory: %w", err)
		}
		return fmt.Errorf("failed to release the LRZA global lock: %w", err)
	}
	return nil
}

func weakETagOrEmpty(version string) string {
	if version == "" {
		return ""
	}
	return weakETag(version)
}

// newSyncRun creates a run with the search parameters for this cycle. The first sync (no timestamp
// known) is a full search of current resources; later syncs are incremental _history queries with
// _since. Both pin newest-first ordering so deduplication can keep the first entry per resource.
func (c *Component) newSyncRun(since time.Time) *syncRun {
	params := url.Values{
		"_count": []string{strconv.Itoa(searchPageSize)},
		// Pin newest-first ordering: deduplication relies on it (a history Bundle is sorted with
		// oldest versions last). Don't trust the server default.
		"_sort": []string{"-_lastUpdated"},
	}
	if !since.IsZero() {
		params.Set("_since", since.Format(time.RFC3339Nano))
	}
	return &syncRun{
		queryStart:   time.Now(),
		searchParams: params,
	}
}

// incremental selects the read mode, derived from the search parameters: with a _since value set it
// does an incremental _history query; without one it does a full search of current resources (the
// initial sync, when no timestamp is known yet).
func (run *syncRun) incremental() bool {
	return run.searchParams.Has("_since")
}

// syncResourceTypes streams every configured resource type's feed page by page from the trusted
// source and applies each page as its own transaction to the query directory (see queryResourceType
// and syncPage). The first sync reads current resources via a full search (so it imports only what
// currently exists, with no deletions to replay); later syncs read changes via _history.
func (c *Component) syncResourceTypes(ctx context.Context, run *syncRun) error {
	for i, resourceType := range resourceTypes {
		dedup := libfhir.NewHistoryDeduplicator()
		firstPage := true
		err := c.queryResourceType(ctx, run, resourceType, func(page *fhir.Bundle) error {
			if i == 0 && firstPage && page.Meta != nil && page.Meta.LastUpdated != nil && *page.Meta.LastUpdated != "" {
				run.sourceLastUpdated = page.Meta.LastUpdated
			}
			firstPage = false
			if err := c.syncPage(ctx, run, dedup, page.Entry); err != nil {
				return err
			}
			if run.pageDone != nil {
				run.pageDone()
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to query %s: %w", resourceType, err)
		}
	}
	return nil
}

// syncPage deduplicates one page's entries against dedup (which must be reused across every page of
// the same resource type's feed - see HistoryDeduplicator), builds a transaction from the survivors,
// and applies it to the query directory.
func (c *Component) syncPage(ctx context.Context, run *syncRun, dedup *libfhir.HistoryDeduplicator, pageEntries []fhir.BundleEntry) error {
	var entries []fhir.BundleEntry
	for _, entry := range pageEntries {
		if dedup.Keep(entry) {
			entries = append(entries, entry)
		}
	}
	c.buildTransaction(ctx, run, entries)
	if len(run.tx.Entry) == 0 {
		return c.renewGlobalLockIfDue(ctx, run.lock)
	}
	return c.applyTransaction(ctx, run)
}

// queryResourceType queries a single resource type, calling onPage for every page as it's fetched,
// so callers can process and apply entries page by page instead of buffering
// the whole feed in memory. It reads the _history endpoint for an incremental sync, or searches the
// resource type directly for the initial full sync.
func (c *Component) queryResourceType(ctx context.Context, run *syncRun, resourceType string, onPage func(*fhir.Bundle) error) error {
	path := resourceType
	if run.incremental() {
		path = resourceType + "/_history"
	}

	var searchSet fhir.Bundle
	if err := c.fhirLRZAClient.SearchWithContext(ctx, "", run.searchParams, &searchSet, fhirclient.AtPath(path)); err != nil {
		return fmt.Errorf("search of %s failed: %w", path, err)
	}

	// Paginate has a page cap of its own, with an error that calls hitting it a possible bug. Lift it and
	// enforce maxPagesPerResourceType here, so the error says which cap was hit.
	pages := 0
	if err := fhirclient.Paginate(ctx, c.fhirLRZAClient, searchSet, func(page *fhir.Bundle) (bool, error) {
		if pages == maxPagesPerResourceType {
			return false, fmt.Errorf("more than %d pages, the page cap (maxPagesPerResourceType)", maxPagesPerResourceType)
		}
		pages++
		if err := onPage(page); err != nil {
			return false, err
		}
		return true, nil
	}, fhirclient.WithMaxIterations(math.MaxInt)); err != nil {
		return fmt.Errorf("processing %s failed: %w", path, err)
	}
	return nil
}

// buildTransaction converts entries into a FHIR transaction bundle for the query directory, stored as
// run.tx. Entries that can't be processed are recorded as warnings rather than failing the whole sync.
func (c *Component) buildTransaction(ctx context.Context, run *syncRun, entries []fhir.BundleEntry) {
	run.tx = fhir.Bundle{
		Type:  fhir.BundleTypeTransaction,
		Entry: make([]fhir.BundleEntry, 0, len(entries)),
	}
	for i, entry := range entries {
		if err := c.appendTransactionEntry(ctx, run, entry); err != nil {
			run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("entry #%d: %s", i, err.Error()))
		}
	}
}

// appendTransactionEntry translates one fetched entry into an upsert or delete against the query
// directory and appends it to run.tx. Each resource is written under an id derived from its source
// URL (see localID), and its references are rewritten to the derived ids of their targets, so an
// update or delete targets its resource without a lookup. meta.source records where it came from.
//
// References stay literal, which is what lets each page be its own transaction. A literal reference
// to a resource that only lands in a later page is accepted, because the query directory doesn't
// enforce referential integrity on write (see searchPageSize). A conditional reference would not be:
// the FHIR server must resolve it within the transaction that carries it.
//
// Entries come from two shapes: _history entries (incremental sync) carry a request whose method is
// POST/PUT (upsert) or DELETE; full-search entries (initial sync) carry only a resource body and no
// request, and are always upserts. Only a DELETE request produces a delete.
//
// This is lrza's trimmed counterpart to mcsd's buildUpdateTransaction: because the source is trusted,
// there is no anti-spoofing validation and no discoverable-directory filtering - every entry is
// imported as-is.
func (c *Component) appendTransactionEntry(ctx context.Context, run *syncRun, entry fhir.BundleEntry) error {
	// A DELETE history entry carries no resource body; its request URL names the resource. Everything
	// else (a history upsert, or a full-search result with no request) is an upsert.
	if entry.Request != nil && entry.Request.Method == fhir.HTTPVerbDELETE {
		resourceType, resourceID, ok := libfhir.TypeAndIDFromReference(entry.Request.Url)
		if !ok {
			return fmt.Errorf("invalid DELETE URL format: %s", entry.Request.Url)
		}
		_, id, err := localID(c.config.LRZABaseUrl, resourceType, resourceID)
		if err != nil {
			return fmt.Errorf("failed to derive local id for DELETE: %w", err)
		}
		slog.DebugContext(ctx, "Deleting resource", slog.String("type", resourceType), slog.String("id", resourceID))
		run.tx.Entry = append(run.tx.Entry, fhir.BundleEntry{
			Request: &fhir.BundleEntryRequest{
				Method: fhir.HTTPVerbDELETE,
				Url:    resourceType + "/" + id,
			},
		})
		return nil
	}

	if entry.Resource == nil {
		return errors.New("entry has neither a resource body nor a DELETE request")
	}
	info, err := libfhir.ExtractResourceInfo(entry.Resource)
	if err != nil {
		return err
	}
	if info.ResourceType == "" {
		return errors.New("resource has no resourceType")
	}
	if info.ID == "" {
		return errors.New("resource has no id")
	}
	// As a plain map, which convertReferencesToLocal walks.
	resourceType, resourceID, resource := info.ResourceType, info.ID, map[string]any(info.Resource)
	sourceURL, id, err := localID(c.config.LRZABaseUrl, resourceType, resourceID)
	if err != nil {
		return fmt.Errorf("failed to derive local id: %w", err)
	}

	setResourceSource(resource, sourceURL)
	resource["id"] = id
	if err := convertReferencesToLocal(resource, c.config.LRZABaseUrl); err != nil {
		return fmt.Errorf("failed to convert references: %w", err)
	}

	resourceJSON, err := json.Marshal(resource)
	if err != nil {
		return err
	}
	slog.DebugContext(ctx, "Updating resource", slog.String("type", resourceType), slog.String("id", resourceID))
	run.tx.Entry = append(run.tx.Entry, fhir.BundleEntry{
		Resource: resourceJSON,
		Request: &fhir.BundleEntryRequest{
			Method: fhir.HTTPVerbPUT,
			Url:    resourceType + "/" + id,
		},
	})
	return nil
}

// localID derives the query directory's id for a source resource: a name-based (v5) UUID of its
// source URL, which is also returned for meta.source. The source's own id can't be reused: a FHIR
// server that hosts the source directory and the query directory as partitions (as HAPI does in the
// sandbox and the test harness) requires client-assigned ids to be unique across partitions. Deriving
// the id from the source URL keeps it deterministic, so writes stay idempotent and references can be
// rewritten without looking anything up.
func localID(sourceBaseURL, resourceType, resourceID string) (sourceURL, id string, err error) {
	sourceURL, err = libfhir.BuildSourceURL(sourceBaseURL, resourceType, resourceID)
	if err != nil {
		return "", "", err
	}
	return sourceURL, uuid.NewSHA1(uuid.NameSpaceURL, []byte(sourceURL)).String(), nil
}

// applyTransaction sends the transaction bundle to the query directory and tallies the per-entry
// outcomes (created/updated/deleted) into the report.
//
// Outcomes are classified by the request method we sent, not by the response status code alone. The
// status is ambiguous on its own: per the FHIR spec a DELETE returns 200 (with a payload) or 204 (no
// payload) for the same result, so mapping 200->updated / 204->deleted would miscount deletes that
// carry an OperationOutcome body as updates. A transaction response keeps one entry per request entry
// in the same order, so the request at the same index tells us which operation each outcome belongs
// to; the status then only distinguishes created (201) from updated (200) within a PUT.
//
// The transaction also carries a write of the global lock that changes it (see applyLockedTransaction), so the page
// only lands while this sync still holds the lock.
func (c *Component) applyTransaction(ctx context.Context, run *syncRun) error {
	next := run.lock.record
	next.sequence++
	if !run.incremental() && next.fullSyncSince == nil {
		// The first page with data of a full sync records where the sync started, so an instance that finishes it
		// after an interruption hands this boundary over (see finishSync). An earlier attempt's boundary is kept.
		boundary := c.syncedUpToTime(ctx, run)
		next.fullSyncSince = &boundary
	}
	responses, err := c.applyLockedTransaction(ctx, run.lock, run.tx.Entry, next)
	if err != nil {
		return fmt.Errorf("failed to apply LRZA update to query directory: %w", err)
	}
	run.tallyTransactionResult(fhir.Bundle{Entry: responses})
	return nil
}

// tallyTransactionResult classifies each response entry against the request that produced it (same
// index, since transaction responses preserve request order) and accumulates the counts and warnings
// onto the run's report. See applyTransaction for why classification is by request method.
func (run *syncRun) tallyTransactionResult(txResult fhir.Bundle) {
	for i, entry := range txResult.Entry {
		if entry.Response == nil {
			run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("Skipping entry with no response: #%d", i))
			continue
		}
		status := entry.Response.Status
		method, ok := requestMethodAt(run.tx, i)
		if !ok {
			run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("Response #%d has no matching request to classify (status=%q, url=%v)", i, status, entry.FullUrl))
			continue
		}
		switch method {
		case fhir.HTTPVerbDELETE:
			if strings.HasPrefix(status, "2") {
				run.report.CountDeleted++
			} else {
				run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("Unexpected status %q for DELETE (url=%v)", status, entry.FullUrl))
			}
		case fhir.HTTPVerbPUT:
			switch {
			case strings.HasPrefix(status, "201"):
				run.report.CountCreated++
			case strings.HasPrefix(status, "2"):
				// Any other 2xx (200, or 204 with no body) is a successful upsert of an existing resource.
				run.report.CountUpdated++
			default:
				run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("Unexpected status %q for PUT (url=%v)", status, entry.FullUrl))
			}
		default:
			run.report.Warnings = append(run.report.Warnings, fmt.Sprintf("Unexpected request method for response #%d (status=%q, url=%v)", i, status, entry.FullUrl))
		}
	}
}

// requestMethodAt returns the HTTP method of the request entry at index i in the transaction bundle.
// Transaction responses preserve request order, so this correlates a response outcome with the
// operation that produced it. ok is false when there is no request entry at that index.
func requestMethodAt(tx fhir.Bundle, i int) (method fhir.HTTPVerb, ok bool) {
	if i < len(tx.Entry) && tx.Entry[i].Request != nil {
		return tx.Entry[i].Request.Method, true
	}
	return method, false
}

// syncedUpToTime returns the time to save as "synced up to": the _since value for the next incremental
// sync. It prefers the search result Bundle's meta.lastUpdated (the LRZA's own clock, avoiding skew)
// and falls back to the local query start time minus a buffer.
func (c *Component) syncedUpToTime(ctx context.Context, run *syncRun) time.Time {
	if run.sourceLastUpdated != nil {
		if sourceTime, err := time.Parse(time.RFC3339Nano, *run.sourceLastUpdated); err == nil {
			return sourceTime
		}
	}
	slog.WarnContext(ctx, "Bundle meta.lastUpdated not available or invalid, using local time with buffer - may cause clock skew issues", logging.FHIRServer(c.config.LRZABaseUrl))
	return run.queryStart.Add(-clockSkewBuffer)
}

// finalizedReport returns the run's report with nil slices replaced by empty ones, for a nicer JSON
// REST response.
func (run *syncRun) finalizedReport() UpdateReport {
	report := run.report
	if report.Warnings == nil {
		report.Warnings = []string{}
	}
	if report.Errors == nil {
		report.Errors = []string{}
	}
	return report
}

// setResourceSource sets meta.source on a resource and drops the source server's versionId and
// lastUpdated, which are meaningless in the query directory.
func setResourceSource(resource map[string]any, source string) {
	meta, ok := resource["meta"].(map[string]any)
	if !ok {
		meta = make(map[string]any)
		resource["meta"] = meta
	}
	meta["source"] = source
	delete(meta, "versionId")
	delete(meta, "lastUpdated")
}

// convertReferencesToLocal rewrites every relative "ResourceType/id" reference in the resource to
// the target's id in the query directory (see localID). The target doesn't have to exist yet.
func convertReferencesToLocal(obj any, sourceBaseURL string) error {
	switch v := obj.(type) {
	case map[string]any:
		if ref, ok := v["reference"].(string); ok {
			parts := strings.Split(ref, "/")
			if len(parts) == 2 {
				_, id, err := localID(sourceBaseURL, parts[0], parts[1])
				if err != nil {
					return fmt.Errorf("failed to derive local id for reference: %w", err)
				}
				v["reference"] = parts[0] + "/" + id
			}
		}
		for _, value := range v {
			if err := convertReferencesToLocal(value, sourceBaseURL); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := convertReferencesToLocal(item, sourceBaseURL); err != nil {
				return err
			}
		}
	}
	return nil
}
