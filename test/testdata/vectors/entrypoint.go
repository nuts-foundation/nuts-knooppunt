package vectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/hapi"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/lrza"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/nvi"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/pip"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/plataan"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/pool"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/sunflower"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/caramel"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/caramel/to"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

type KnooppuntSystemDetails struct {
	MCSD KnooppuntMCSDDetails
}

type FHIRAPIDetails struct {
	FHIRBaseURL *url.URL
}

type KnooppuntMCSDDetails struct {
	AdminFHIRBaseURL *url.URL
	QueryFHIRBaseURL *url.URL
}

type Details struct {
	Knooppunt KnooppuntSystemDetails
	LRZa      FHIRAPIDetails
	NVI       FHIRAPIDetails
	PIP       FHIRAPIDetails
}

// allTenants returns every HAPI tenant the seed manages, in creation order.
func allTenants() []hapi.Tenant {
	return []hapi.Tenant{
		{Name: "knpt-mcsd-query", ID: 2},
		{Name: "knpt-mcsd-admin", ID: 1},
		lrza.HAPITenant(),
		sunflower.PatientsHAPITenant(),
		nvi.HAPITenant(),
		pip.HAPITenant(),
		plataan.PatientsHAPITenant(),
	}
}

// Load seeds all FHIR test data into HAPI: the central mCSD addressing
// directory (every care organization's own Organization + Endpoint
// resources), the PIP, and the demo-patient pool's clinical resources on both
// the Plataan and Zonnebloem sides.
//
// Load is idempotent: every write is a PUT-by-fixed-id upsert and there is no
// destructive $expunge, so re-running Load (first boot, re-seed) restores the
// seeded resources without touching resources it does not own. It does not
// register NVI Lists — those go through the Knooppunt; call SeedNVI for that.
//
// The endpoint addresses Load publishes in the directory come from the SEED_*
// variables (see sunflower.EndpointAddressEnvVar), which a deployment sets on
// the seed alone. That is why ResetGlobal, which runs in the sandbox, reloads
// only the patient fixtures.
func Load(hapiBaseURL *url.URL) (*Details, error) {
	ctx := context.Background()

	knptMCSDAdminHAPITenant := hapi.Tenant{Name: "knpt-mcsd-admin", ID: 1}
	knptMCSDQueryHAPITenant := hapi.Tenant{Name: "knpt-mcsd-query", ID: 2}
	lrzaRootDirectoryHAPITenant := lrza.HAPITenant()
	nviTenant := nvi.HAPITenant()
	pipTenant := pip.HAPITenant()

	hapiDefaultFHIRClient := fhirclient.New(hapiBaseURL, http.DefaultClient, nil)

	// Create tenants (idempotent: an "already exists" partition error is ignored).
	for _, tenant := range allTenants() {
		if err := hapi.CreateTenant(ctx, tenant, hapiDefaultFHIRClient); err != nil {
			return nil, fmt.Errorf("create HAPI tenant: %w", err)
		}
	}

	//
	// Central mCSD addressing directory: every care organization's own
	// Organization + Endpoint resources, in one directory (Care2Cure,
	// Sunflower/Zonnebloem, Plataan). Organizations and Endpoints reference each
	// other (Organization.endpoint, Endpoint.managingOrganization), so no write
	// order satisfies HAPI's referential integrity check; one transaction does.
	//
	if err := putResourcesInTransaction(ctx, lrzaRootDirectoryHAPITenant.FHIRClient(hapiBaseURL), lrza.Resources()); err != nil {
		return nil, fmt.Errorf("seed mCSD addressing directory resources: %w", err)
	}

	//
	// Patients: Zonnebloem's own, and the demo patient pool, with its Plataan-side
	// data in the plataan-patients tenant and its Zonnebloem-side data in the
	// existing sunflower-patients tenant.
	//
	if err := loadPatientFixtures(ctx, hapiBaseURL); err != nil {
		return nil, err
	}

	//
	// Policy information point
	//
	if err := putResources(ctx, pipTenant.FHIRClient(hapiBaseURL), pip.Resources(hapiBaseURL)); err != nil {
		return nil, fmt.Errorf("seed pip resources: %w", err)
	}

	return &Details{
		Knooppunt: KnooppuntSystemDetails{
			MCSD: KnooppuntMCSDDetails{
				AdminFHIRBaseURL: knptMCSDAdminHAPITenant.BaseURL(hapiBaseURL),
				QueryFHIRBaseURL: knptMCSDQueryHAPITenant.BaseURL(hapiBaseURL),
			},
		},
		LRZa: FHIRAPIDetails{FHIRBaseURL: lrzaRootDirectoryHAPITenant.BaseURL(hapiBaseURL)},
		NVI:  FHIRAPIDetails{FHIRBaseURL: nviTenant.BaseURL(hapiBaseURL)},
		PIP:  FHIRAPIDetails{FHIRBaseURL: pipTenant.BaseURL(hapiBaseURL)},
	}, nil
}

// loadPatientFixtures PUTs the seeded clinical resources into both patient
// tenants: the stores ResetGlobal clears, and so the only ones it reloads.
func loadPatientFixtures(ctx context.Context, hapiBaseURL *url.URL) error {
	zonnebloem := sunflower.PatientsHAPITenant().FHIRClient(hapiBaseURL)
	if err := putResources(ctx, zonnebloem, sunflower.PatientsResources()); err != nil {
		return fmt.Errorf("seed sunflower patients resources: %w", err)
	}
	if err := putResources(ctx, plataan.PatientsHAPITenant().FHIRClient(hapiBaseURL), pool.PlataanResources()); err != nil {
		return fmt.Errorf("seed pool plataan resources: %w", err)
	}
	if err := putResources(ctx, zonnebloem, pool.ZonnebloemResources()); err != nil {
		return fmt.Errorf("seed pool zonnebloem resources: %w", err)
	}
	return nil
}

// ExpungeAll removes ALL data from the HAPI server (system-level $expunge),
// every tenant, not just the ones this package seeds.
//
// DANGER: this is unconditionally destructive and is NOT part of the normal seed
// path (Load is non-destructive and idempotent). It exists for the e2e test
// harness, which reuses HAPI containers and needs a clean store between tests.
// Never point it at a HAPI instance whose contents you care about; for restoring
// the demo dataset use ResetGlobal, which expunges only the mutable tenants.
func ExpungeAll(hapiBaseURL *url.URL) error {
	client := fhirclient.New(hapiBaseURL, http.DefaultClient, nil)
	return client.CreateWithContext(context.Background(), fhir.Parameters{
		Parameter: []fhir.ParametersParameter{
			{
				Name:         "expungeEverything",
				ValueBoolean: to.Ptr(true),
			},
		},
	}, nil, fhirclient.AtPath("/$expunge"))
}

// putResourcesInTransaction PUT-upserts the resources by their fixed ids into
// the given tenant in one transaction, for resources that reference each other.
func putResourcesInTransaction(ctx context.Context, client fhirclient.Client, resources []fhir.HasId) error {
	tx := fhir.Bundle{Type: fhir.BundleTypeTransaction}
	for _, resource := range resources {
		data, err := json.Marshal(resource)
		if err != nil {
			return err
		}
		tx.Entry = append(tx.Entry, fhir.BundleEntry{
			Resource: data,
			Request: &fhir.BundleEntryRequest{
				Method: fhir.HTTPVerbPUT,
				Url:    caramel.ResourceType(resource) + "/" + *resource.GetId(),
			},
		})
	}
	if err := client.CreateWithContext(ctx, tx, nil, fhirclient.AtPath("/")); err != nil {
		return fmt.Errorf("upsert transaction: %w", err)
	}
	return nil
}

// putResources PUT-upserts each resource by its fixed id into the given tenant.
func putResources(ctx context.Context, client fhirclient.Client, resources []fhir.HasId) error {
	for _, resource := range resources {
		path := caramel.ResourceType(resource) + "/" + *resource.GetId()
		if err := client.UpdateWithContext(ctx, path, resource, nil); err != nil {
			return fmt.Errorf("upsert %s: %w", path, err)
		}
	}
	return nil
}

// SeedNVI registers every pool patient's NVI localization Lists through the
// Knooppunt's internal /nvi endpoint: one List per data category De Zonnebloem
// holds, and nothing on De Plataan's side, which the sandbox publishes when a
// patient is shared. It is idempotent: each registration is a delete-then-create
// per subject+custodian+client, so running SeedNVI repeatedly yields exactly one
// List per patient per custodian per category.
//
// The delete inside Register is scoped to the registering client (see
// nvi.Register), so SeedNVI cannot remove what the sandbox published under its
// own client id; ResetGlobal does that by name.
//
// knooppuntInternalBaseURL is the Knooppunt internal API base (e.g.
// http://knooppunt:8081); the /nvi path is appended here.
func SeedNVI(ctx context.Context, knooppuntInternalBaseURL *url.URL) error {
	nviBaseURL := knooppuntInternalBaseURL.JoinPath("nvi")
	for _, patient := range pool.Patients() {
		for _, reg := range patient.NVIRegistrations() {
			if err := nvi.Register(ctx, nviBaseURL, reg); err != nil {
				return fmt.Errorf("seed NVI for patient %s: %w", patient.Key, err)
			}
		}
	}
	return nil
}

// SandboxTarget names the stack a reset or recycle acts on, and the identity it
// acts as. The client id travels with the URLs on purpose: the sandbox publishes
// under a configurable client (SANDBOX_NVI_CLIENT_ID) and the cleanup delete is
// scoped to it, so a cleanup holding a different id removes nothing while
// reporting a restored dataset.
type SandboxTarget struct {
	HAPIBaseURL              *url.URL
	KnooppuntInternalBaseURL *url.URL

	// MitzMockBaseURL is nil when no mock is configured. Cleanup then cannot run
	// and the caller is told so; see clearMitzSubscriptions.
	MitzMockBaseURL *url.URL

	// NVIClientID is the client the sandbox publishes under. Empty means the
	// compiled-in default, which is what the sandbox share flow uses when
	// SANDBOX_NVI_CLIENT_ID is unset. Not the seed: SeedNVI publishes De
	// Zonnebloem's registrations, under pool.ZonnebloemClientID.
	NVIClientID string

	// OnMitzWatermark is called with the watermark a consent cleanup at the mock
	// answered: every change stored before the cleanup has an earlier changedAt.
	// bsn is the patient the cleanup was for, or "" for the cleanup of
	// everything. Not called when the mock gave no answer. Optional.
	OnMitzWatermark func(bsn string, watermark time.Time)
}

func (t SandboxTarget) clientID() string {
	if t.NVIClientID == "" {
		return pool.PlataanClientID
	}
	return t.NVIClientID
}

// ResetGlobal restores the seeded dataset to its fixtures ("restore fixtures"
// path). It clears the mutable stores, removing any user-created records (which
// have random ids a plain re-seed cannot overwrite), then reloads their fixtures
// and re-runs SeedNVI, removes the localization records the sandbox published on
// De Plataan's side, clears the mock Mitz's captured consent subscriptions and
// restores its consent answers to the configured default. Every pool patient
// ends up unshared, which is the state a demo starts from.
//
// The addressing directory and the policy-information-point tenant keep what
// the seed wrote, and the query directory keeps what the last LRZA sync copied
// from the directory. A demo never changes them, and the endpoint addresses in
// the directory depend on the deployment, which configures them on the seed
// alone (the SEED_* variables in the sunflower and plataan packages). The
// sandbox runs ResetGlobal without them, so reloading the directory here would
// publish the localhost defaults in their place, and the next LRZA sync would
// copy those into the query directory.
//
// Clearing is per-resource deletion within the tenant, not $expunge; see
// clearTenant for why the expunge form cannot be used here.
//
// Known gap: NVI Lists registered during a demo under a BSN outside the pool
// survive a global reset. The NVI tenant's pseudonymization interceptor rejects
// any List search not scoped to a patient/subject/source, so they cannot be
// enumerated to be deleted, and SeedNVI's delete-then-create only covers the
// pool's own BSNs. DESIGN §5.6 wants those gone; doing so needs the Knooppunt to
// expose a custodian-scoped listing (or the seed to track what it registered).
//
// An unconfigured or unreachable mock Mitz yields ErrPartialReset rather than
// failing the whole reset or claiming a clean slate that does not exist; see
// clearMitzSubscriptions.
func ResetGlobal(ctx context.Context, target SandboxTarget) error {
	hapiBaseURL := target.HAPIBaseURL
	knooppuntInternalBaseURL := target.KnooppuntInternalBaseURL
	// Clear the mutable patient stores so user-created (random-id) records go.
	//
	// The NVI tenant is NOT cleared this way: its pseudonymization interceptor
	// rejects a List search that is not scoped to a patient/subject/source, so
	// there is no way to enumerate "every List" in it. SeedNVI below restores De
	// Zonnebloem's registrations, and the loop after it removes the ones the
	// sandbox published; see the known limitation in test/testdata/README.md for
	// what still survives.
	for _, tenant := range []hapi.Tenant{
		sunflower.PatientsHAPITenant(),
		plataan.PatientsHAPITenant(),
	} {
		if err := clearTenant(ctx, tenant.FHIRClient(hapiBaseURL)); err != nil {
			return fmt.Errorf("clear tenant %s: %w", tenant.Name, err)
		}
	}

	if err := loadPatientFixtures(ctx, hapiBaseURL); err != nil {
		return fmt.Errorf("reload fixtures: %w", err)
	}
	if err := SeedNVI(ctx, knooppuntInternalBaseURL); err != nil {
		return fmt.Errorf("reseed NVI: %w", err)
	}

	// Remove what the demo published on De Plataan's side, so every patient goes
	// back to the pool unshared, which is what the callers tell the presenter.
	// SeedNVI cannot: it registers De Zonnebloem only, under its own client id,
	// and nvi.Register's delete never reaches another client's records.
	nviBaseURL := knooppuntInternalBaseURL.JoinPath("nvi")
	var stillShared []string
	for _, patient := range pool.Patients() {
		if err := nvi.DeleteForClient(ctx, nviBaseURL, plataan.URA, patient.BSN, target.clientID()); err != nil {
			return fmt.Errorf("unshare patient %s: %w", patient.Key, err)
		}
		remaining, err := nvi.ListsForCustodian(ctx, nviBaseURL, plataan.URA, patient.BSN)
		if err != nil {
			return fmt.Errorf("verify patient %s is unshared: %w", patient.Key, err)
		}
		if len(remaining) > 0 {
			stillShared = append(stillShared, patient.Key)
		}
	}

	// Last, and its error returned last: a partial-cleanup warning must not mask
	// a real restoration failure above it.
	if err := clearMitzState(ctx, target, url.Values{}, ""); err != nil {
		return err
	}
	return unsharedOrPartial(stillShared)
}

// unsharedOrPartial turns surviving De Plataan registrations into a warning
// rather than letting the caller report a clean restore over them. The delete is
// scoped by client (nvi.Register), so it cannot reach records this installation
// did not write, and there are two ways to hold some: the branch's earlier seed
// wrote De Plataan under a different identifier system and Compose reuses the
// HAPI container, and an operator who changes SANDBOX_NVI_CLIENT_ID strands what
// the previous value wrote. Checking what is there costs one search per patient.
func unsharedOrPartial(stillShared []string) error {
	if len(stillShared) == 0 {
		return nil
	}
	return fmt.Errorf("%w: these patients are still registered under De Plataan by a client this cleanup does not match, so they remain findable: %s",
		ErrPartialReset, strings.Join(stillShared, ", "))
}

// ErrPartialReset reports that the dataset was restored but something optional
// could not be cleared. Callers surface it rather than treating the reset as
// clean or as failed: both readings are wrong.
var ErrPartialReset = errors.New("reset completed with warnings")

// clearMitzSubscriptions drops captured consent subscriptions from the mock
// Mitz, so a reset restores a clean consent state (DESIGN §5.6). An empty scope
// clears everything; providerid and patientid narrow it to one pair.
//
// A nil URL yields ErrPartialReset, not success: the sandbox subscribes through
// the Knooppunt, which reaches Mitz whether or not MITZMOCK_URL is set, so a
// subscription can exist that this cannot clear, and nil would report a clean
// consent state over it. A configured but unreachable mock is the same answer;
// failing the whole reset instead would make demo cleanup depend on a mock.
func clearMitzSubscriptions(ctx context.Context, mitzMockBaseURL *url.URL, scope url.Values) error {
	if mitzMockBaseURL == nil {
		return fmt.Errorf("%w: no mock Mitz is configured, so consent subscriptions were not cleared", ErrPartialReset)
	}
	endpoint := mitzMockBaseURL.JoinPath("abonnementen", "fhir", "Subscription")
	if len(scope) > 0 {
		endpoint.RawQuery = scope.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint.String(), nil)
	if err != nil {
		return fmt.Errorf("%w: build Mitz cleanup request: %w", ErrPartialReset, err)
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("%w: Mitz subscriptions were not cleared: %w", ErrPartialReset, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("%w: Mitz cleanup returned %s", ErrPartialReset, res.Status)
	}
	return nil
}

// clearMitzConsent restores the mock Mitz's consent answers to its configured
// default, for one patient or, with an empty bsn, for all, and returns the
// watermark the mock answered. Like clearMitzSubscriptions it reports a mock
// that is unconfigured or unreachable as ErrPartialReset: a consent override
// that survives a reset is exactly the kind of state a clean reset claims is
// gone.
func clearMitzConsent(ctx context.Context, mitzMockBaseURL *url.URL, bsn string) (time.Time, error) {
	if mitzMockBaseURL == nil {
		return time.Time{}, fmt.Errorf("%w: no mock Mitz is configured, so consent answers were not restored", ErrPartialReset)
	}
	endpoint := mitzMockBaseURL.JoinPath("mock", "consent")
	if bsn != "" {
		endpoint = endpoint.JoinPath(bsn)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint.String(), nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: build Mitz consent cleanup request: %w", ErrPartialReset, err)
	}
	// Longer than the subscription cleanup: the mock makes this wait for a
	// change that is still being delivered, which may take its whole budget.
	res, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: Mitz consent answers were not restored: %w", ErrPartialReset, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("%w: Mitz consent cleanup returned %s", ErrPartialReset, res.Status)
	}
	var answer struct {
		Watermark time.Time `json:"watermark"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&answer); err != nil || answer.Watermark.IsZero() {
		return time.Time{}, fmt.Errorf("%w: Mitz consent cleanup answered no watermark", ErrPartialReset)
	}
	return answer.Watermark, nil
}

// clearMitzState runs both cleanups at the mock. They are independent, so both
// are attempted and their warnings joined; errors.Is still finds
// ErrPartialReset in the result.
func clearMitzState(ctx context.Context, target SandboxTarget, scope url.Values, bsn string) error {
	subscriptionsErr := clearMitzSubscriptions(ctx, target.MitzMockBaseURL, scope)
	watermark, consentErr := clearMitzConsent(ctx, target.MitzMockBaseURL, bsn)
	if consentErr == nil && target.OnMitzWatermark != nil {
		target.OnMitzWatermark(bsn, watermark)
	}
	return errors.Join(subscriptionsErr, consentErr)
}

// RecyclePatient restores a single pool patient to its seeded, unshared state
// without touching any other patient: it removes that patient's De Plataan NVI
// registration and consent subscription, restores the mock Mitz's consent
// answer for that patient to the configured default, re-registers De
// Zonnebloem's, and re-PUTs its seeded FHIR resources by fixed id.
//
// The subscription is part of that state (DESIGN §5.7): left behind, it returns
// a patient who is unshared in the NVI and still subscribed at Mitz, so the next
// share finds the existing subscription and the "restored" notice was untrue.
//
// It also deletes the records added for that patient in De Zonnebloem's EHR,
// found by the pool.UserCreatedTagSystem tag. An untagged record someone else
// added stays until a global reset, which clears the whole tenant.
func RecyclePatient(ctx context.Context, target SandboxTarget, patientKey string) error {
	hapiBaseURL := target.HAPIBaseURL
	patient, ok := pool.PatientByKey(patientKey)
	if !ok {
		return fmt.Errorf("unknown pool patient: %q", patientKey)
	}

	// Remove De Plataan's registration, which exists only if the patient was
	// shared during a demo, and re-publish the seeded one.
	nviBaseURL := target.KnooppuntInternalBaseURL.JoinPath("nvi")
	if err := nvi.DeleteForClient(ctx, nviBaseURL, plataan.URA, patient.BSN, target.clientID()); err != nil {
		return fmt.Errorf("recycle: remove plataan NVI registration for %s: %w", patient.Key, err)
	}
	for _, reg := range patient.NVIRegistrations() {
		if err := nvi.Register(ctx, nviBaseURL, reg); err != nil {
			return fmt.Errorf("recycle NVI for patient %s: %w", patient.Key, err)
		}
	}

	// Records added in De Zonnebloem's EHR during a demo go first. They carry the
	// user-created tag and a server-assigned id, so the re-PUT below cannot
	// overwrite them.
	zonnebloem := sunflower.PatientsHAPITenant().FHIRClient(hapiBaseURL)
	if err := deleteUserCreated(ctx, zonnebloem, "Patient/"+patient.ZonnebloemPatientID); err != nil {
		return fmt.Errorf("recycle: remove records added for patient %s: %w", patient.Key, err)
	}

	// Re-PUT the seeded FHIR resources by fixed id.
	if err := putResources(ctx, plataan.PatientsHAPITenant().FHIRClient(hapiBaseURL), patient.PlataanResources()); err != nil {
		return fmt.Errorf("recycle plataan resources for patient %s: %w", patient.Key, err)
	}
	if err := putResources(ctx, zonnebloem, patient.ZonnebloemResources()); err != nil {
		return fmt.Errorf("recycle zonnebloem resources for patient %s: %w", patient.Key, err)
	}

	// Scoped to this patient: clearing the store would cancel a concurrent demo's
	// subscription, the one thing a per-patient recycle promises not to do. After
	// the restore steps, so a cleanup warning cannot mask a failure above it.
	if err := clearMitzState(ctx, target, url.Values{
		"providerid": {plataan.URA}, "patientid": {patient.BSN},
	}, patient.BSN); err != nil {
		return err
	}

	// The same check the global reset makes: the client-scoped delete cannot
	// reach a registration another client wrote, and "restored" would be untrue
	// over one.
	remaining, err := nvi.ListsForCustodian(ctx, nviBaseURL, plataan.URA, patient.BSN)
	if err != nil {
		return fmt.Errorf("verify patient %s is unshared: %w", patient.Key, err)
	}
	if len(remaining) > 0 {
		return unsharedOrPartial([]string{patient.Key})
	}
	return nil
}

// userCreatedTypes are the resource types De Zonnebloem's EHR creates.
var userCreatedTypes = []string{"AllergyIntolerance"}

// maxUserCreatedRounds bounds deleteUserCreated. A store that still answers with
// tagged records after this many rounds of deletes is not deleting them.
const maxUserCreatedRounds = 10

// freshResults asks HAPI not to answer from its cache of identical searches,
// which it keeps for a minute by default. A recycle or reset sends the same
// searches every time it runs, so without it a second run within the minute
// would see the store as the first one did and leave what was added in between.
var freshResults = fhirclient.RequestHeaders(http.Header{"Cache-Control": {"no-cache"}})

// deleteUserCreated deletes one patient's records that carry the user-created
// tag, in the tenant the client points at. It searches again after each round of
// deletes rather than following next links, which would page through a result
// set it is shrinking.
func deleteUserCreated(ctx context.Context, client fhirclient.Client, patientRef string) error {
	for _, resourceType := range userCreatedTypes {
		for round := 0; ; round++ {
			var bundle fhir.Bundle
			err := client.SearchWithContext(ctx, resourceType, url.Values{
				"patient": {patientRef},
				"_tag":    {pool.UserCreatedTagSystem + "|" + pool.UserCreatedTagCode},
				"_count":  {"100"},
			}, &bundle, freshResults)
			if err != nil {
				return fmt.Errorf("search %s tagged user-created: %w", resourceType, err)
			}
			ids, err := entryIDs(bundle, resourceType)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				break
			}
			if round == maxUserCreatedRounds {
				return fmt.Errorf("%s records tagged user-created for %s are still there after %d rounds of deletes",
					resourceType, patientRef, maxUserCreatedRounds)
			}
			for _, id := range ids {
				if err := client.DeleteWithContext(ctx, resourceType+"/"+id); err != nil {
					return fmt.Errorf("delete %s/%s: %w", resourceType, id, err)
				}
			}
		}
	}
	return nil
}

// entryIDs returns the ids of a search bundle's entries of one resource type. An
// OperationOutcome a server adds to a search result is not a record.
func entryIDs(bundle fhir.Bundle, resourceType string) ([]string, error) {
	var ids []string
	for _, entry := range bundle.Entry {
		var resource struct {
			ResourceType string `json:"resourceType"`
			ID           string `json:"id"`
		}
		if err := json.Unmarshal(entry.Resource, &resource); err != nil {
			return nil, fmt.Errorf("parse search entry: %w", err)
		}
		if resource.ResourceType == resourceType && resource.ID != "" {
			ids = append(ids, resource.ID)
		}
	}
	return ids, nil
}

// mutableResourceTypes are the resource types the reset paths clear from the
// mutable tenants. It covers the types the pool seeds on both sides, the NVI
// List, plus the types a demo can create (Observation, DocumentReference), so
// user-created records are removed and not just the seeded fixtures.
var mutableResourceTypes = []string{
	"AllergyIntolerance",
	"Condition",
	"DocumentReference",
	"List",
	"MedicationRequest",
	"Observation",
	"Patient",
}

// clearTenant removes all data in a single HAPI partition, leaving the partition
// itself intact.
//
// It deliberately does NOT use $expunge with expungeEverything: HAPI treats that
// parameter as server-wide regardless of the tenant in the request path, so it
// deletes every partition's data AND the PartitionEntity rows defining the
// partitions — leaving every tenant unresolvable ("Partition name ... is not
// valid") until the server is rebuilt. See TestResetGlobal_PreservesPartitions.
//
// The conditional-delete form (`?_lastUpdated=gt...&_expunge=true`) is correctly
// partition-scoped but asynchronous: it enqueues a Batch2 DELETE_EXPUNGE job that
// only runs on HAPI's job-maintenance schedule (60s by default), which is far too
// slow for a reset behind a UI button. So this searches each resource type and
// deletes by id, which is synchronous and partition-scoped.
func clearTenant(ctx context.Context, client fhirclient.Client) error {
	for _, resourceType := range mutableResourceTypes {
		ids, err := searchResourceIDs(ctx, client, resourceType)
		if err != nil {
			return fmt.Errorf("search %s: %w", resourceType, err)
		}
		for _, id := range ids {
			// _cascade=delete because HAPI refuses to delete a resource that is
			// still referenced: a demo can create records of types this list does
			// not know about (Observation.subject -> Patient being the common
			// one), and those would otherwise block the Patient delete and fail
			// the whole reset.
			if err := client.DeleteWithContext(ctx, resourceType+"/"+id,
				fhirclient.QueryParam("_cascade", "delete")); err != nil {
				return fmt.Errorf("delete %s/%s: %w", resourceType, id, err)
			}
		}
	}
	return nil
}

// searchResourceIDs returns the ids of every resource of the given type in the
// client's tenant, following pagination via the bundle's "next" link.
func searchResourceIDs(ctx context.Context, client fhirclient.Client, resourceType string) ([]string, error) {
	var ids []string
	var bundle fhir.Bundle
	if err := client.SearchWithContext(ctx, resourceType, url.Values{"_count": {"500"}}, &bundle, freshResults); err != nil {
		return nil, err
	}
	for {
		for _, entry := range bundle.Entry {
			var resource struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(entry.Resource, &resource); err != nil {
				return nil, fmt.Errorf("parse search entry: %w", err)
			}
			if resource.ID != "" {
				ids = append(ids, resource.ID)
			}
		}

		next := bundleNextLink(bundle)
		if next == nil {
			return ids, nil
		}
		bundle = fhir.Bundle{}
		if err := client.ReadWithContext(ctx, "", &bundle, fhirclient.AtUrl(next)); err != nil {
			return nil, fmt.Errorf("follow next page: %w", err)
		}
	}
}

// bundleNextLink returns the bundle's "next" pagination link, or nil.
func bundleNextLink(bundle fhir.Bundle) *url.URL {
	for _, link := range bundle.Link {
		if link.Relation != "next" {
			continue
		}
		next, err := url.Parse(link.Url)
		if err != nil {
			return nil
		}
		return next
	}
	return nil
}
