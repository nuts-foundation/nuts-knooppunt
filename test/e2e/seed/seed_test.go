// Package seed contains end-to-end tests for the GF Sandbox canonical dataset
// (issue #542, epic E5): the Plataan organization, the demo-patient pool, the
// NVI localization registrations, and the reset/recycle paths.
package seed

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/lib/bsnutil"
	"github.com/nuts-foundation/nuts-knooppunt/lib/coding"
	"github.com/nuts-foundation/nuts-knooppunt/test/e2e/harness"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/hapi"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/lrza"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/nvi"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/plataan"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/pool"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/sunflower"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/caramel/to"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

func zonnebloemURA() string { return sunflower.URA }

// sharePlataanAs publishes De Plataan's localization records for one patient
// under clientID, which is what a demo run does and what "restored to the seeded
// fixtures" has to undo, and requires the share to be visible before returning.
func sharePlataanAs(t *testing.T, h harness.Details, p pool.PoolPatient, clientID string) {
	t.Helper()
	nviBaseURL := h.KnooppuntInternalBaseURL.JoinPath("nvi")
	require.NoError(t, nvi.Register(t.Context(), nviBaseURL, nvi.Registration{
		CustodianURA: plataan.URA, BSN: p.BSN, ClientID: clientID, Categories: p.PlataanCategories(),
	}))
	before, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, plataan.URA, p.BSN)
	require.NoError(t, err)
	require.NotEmptyf(t, before, "precondition: %s is shared under client %s", p.Key, clientID)
}

// sharePlataan is sharePlataanAs under the client id the sandbox publishes with.
func sharePlataan(t *testing.T, h harness.Details, p pool.PoolPatient) {
	t.Helper()
	sharePlataanAs(t, h, p, pool.PlataanClientID)
}

// requireUnshared asserts the patient went back to the pool unshared.
func requireUnshared(t *testing.T, h harness.Details, p pool.PoolPatient) {
	t.Helper()
	after, err := nvi.ListsForCustodian(t.Context(), h.KnooppuntInternalBaseURL.JoinPath("nvi"),
		plataan.URA, p.BSN)
	require.NoError(t, err)
	require.Emptyf(t, after, "the notice says %s was restored, so the share must be gone", p.Key)
}

// requireZonnebloemSeeded asserts the source side holds exactly the seeded
// registration, which E4 depends on.
func requireZonnebloemSeeded(t *testing.T, h harness.Details, p pool.PoolPatient, msgAndArgs ...any) {
	t.Helper()
	lists, err := nvi.ListsForCustodian(t.Context(), h.KnooppuntInternalBaseURL.JoinPath("nvi"),
		zonnebloemURA(), p.BSN)
	require.NoError(t, err)
	if len(msgAndArgs) == 0 {
		msgAndArgs = []any{"the source side must hold %s's seeded registration", p.Key}
	}
	require.Equal(t, p.ZonnebloemCategories(), nvi.CategoriesOf(lists), msgAndArgs...)
}

// seededAllergyID is the fixed id of the patient's seeded De Zonnebloem allergy.
// Pool resource ids are deterministic: pool-<key>-<side>-<suffix>.
func seededAllergyID(p pool.PoolPatient) string { return "pool-" + p.Key + "-zonnebloem-allergy" }

// deleteSeededAllergy removes one of the patient's seeded De Zonnebloem fixtures,
// so that "restored" afterwards means something a no-op cannot satisfy. A leaf
// resource, because HAPI refuses to delete the Patient while its children still
// reference it.
func deleteSeededAllergy(t *testing.T, h harness.Details, p pool.PoolPatient) {
	t.Helper()
	zonnebloem := sunflower.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL)
	require.NoError(t, zonnebloem.DeleteWithContext(t.Context(), "AllergyIntolerance/"+seededAllergyID(p)))
}

// requireSeededAllergyRestored asserts the fixture deleteSeededAllergy removed is
// back, by its fixed id.
func requireSeededAllergyRestored(t *testing.T, h harness.Details, p pool.PoolPatient, msgAndArgs ...any) {
	t.Helper()
	var allergy fhir.AllergyIntolerance
	err := sunflower.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL).ReadWithContext(
		t.Context(), "AllergyIntolerance/"+seededAllergyID(p), &allergy)
	if len(msgAndArgs) == 0 {
		msgAndArgs = []any{"%s's seeded allergy must be restored", p.Key}
	}
	require.NoError(t, err, msgAndArgs...)
}

// sandboxTarget points reset and recycle at the harness, mock Mitz included.
// Leaving that URL nil would exercise the unconfigured path in every test that
// only wants a working reset, and the unconfigured path is now a warning.
func sandboxTarget(t *testing.T, h harness.Details) vectors.SandboxTarget {
	t.Helper()
	mockURL, err := url.Parse(h.MockMitzXACML.GetURL())
	require.NoError(t, err)
	return vectors.SandboxTarget{
		HAPIBaseURL:              h.HAPIBaseURL,
		KnooppuntInternalBaseURL: h.KnooppuntInternalBaseURL,
		MitzMockBaseURL:          mockURL,
	}
}

// TestPoolBSNsPassElfproef is the E5 elfproef acceptance: every seeded pool BSN
// passes the 11-proof and none collides with the Nictiz fixture 999911120. This
// lives in the root module so it can use lib/bsnutil across the module boundary.
func TestPoolBSNsPassElfproef(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range pool.Patients() {
		require.Truef(t, bsnutil.ValidElfproef(p.BSN), "pool BSN %s (patient %s) must pass the elfproef", p.BSN, p.Key)
		require.NotEqualf(t, "999911120", p.BSN, "pool BSN must not collide with the Nictiz fixture (patient %s)", p.Key)
		require.Falsef(t, seen[p.BSN], "pool BSN %s is duplicated", p.BSN)
		seen[p.BSN] = true
	}
	require.NotEmpty(t, pool.Patients())
}

func TestSeed_PlataanOrganizationInQueryDirectory(t *testing.T) {
	h := harness.Start(t)

	// Run the LRZA update so the central addressing directory flows into the
	// query directory.
	invokeLRZAUpdate(t, h.KnooppuntInternalBaseURL)

	queryClient := fhirclient.New(h.MCSDQueryFHIRBaseURL, http.DefaultClient, nil)
	org, err := searchOrg(queryClient, plataan.URA)
	require.NoError(t, err)
	require.NotNil(t, org, "Plataan organization (URA %s) should be in the query directory", plataan.URA)
	assert.Equal(t, "Ziekenhuis De Plataan", *org.Name)
}

// The pool seeds De Zonnebloem's side only: it is the source holding the BGZ.
// De Plataan's side is published by the sandbox when a patient is shared, so a
// freshly seeded patient must have nothing under 00000010 (DESIGN §5.7).
//
// Both halves are asserted. Checking only the absence would let a seed that
// registers nothing at all pass, silently removing E4's prerequisite.
func TestSeed_ZonnebloemRegisteredPlataanNot(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	nviBaseURL := h.KnooppuntInternalBaseURL.JoinPath("nvi")

	for _, p := range pool.Patients() {
		zonnebloem, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, zonnebloemURA(), p.BSN)
		require.NoError(t, err)
		require.Equal(t, p.ZonnebloemCategories(), nvi.CategoriesOf(zonnebloem),
			"patient %s should be registered for exactly the categories De Zonnebloem holds", p.Key)

		plataanLists, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, plataan.URA, p.BSN)
		require.NoError(t, err)
		require.Empty(t, plataanLists, "patient %s must start unshared from De Plataan", p.Key)
	}
}

func TestSeed_NVIIsIdempotent(t *testing.T) {
	h := harness.Start(t)

	// Seed twice; delete-then-create must not accumulate duplicates.
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	nviBaseURL := h.KnooppuntInternalBaseURL.JoinPath("nvi")
	for _, p := range pool.Patients() {
		zonnebloem, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, zonnebloemURA(), p.BSN)
		require.NoError(t, err)
		require.Lenf(t, zonnebloem, len(p.ZonnebloemCategories()),
			"patient %s should have one List per category after a double seed, not two", p.Key)

		plataanLists, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, plataan.URA, p.BSN)
		require.NoError(t, err)
		require.Emptyf(t, plataanLists, "patient %s is not seeded from De Plataan's side", p.Key)
	}
}

// TestResetGlobal_PreservesPartitions is the regression guard for the reset path
// destroying HAPI's partition table.
//
// ResetGlobal used to clear each mutable tenant with $expunge and
// expungeEverything=true. HAPI applies that parameter server-wide regardless of
// the tenant in the request path: it deleted every partition's data plus the
// PartitionEntity rows themselves, so afterwards every tenant — including the
// read-only ones the reset must not touch — failed with `Partition name "..." is
// not valid` until the server was rebuilt from scratch.
//
// A single reset was enough to break a freshly seeded stack, and nothing caught
// it because the harness re-runs Load (which recreates the partitions) after
// every expunge.
func TestResetGlobal_PreservesPartitions(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	require.NoError(t, vectors.ResetGlobal(t.Context(), sandboxTarget(t, h)))

	// Every tenant must still resolve — both the mutable ones the reset clears
	// and the read-only ones it must leave alone.
	for _, tenant := range []hapi.Tenant{
		sunflower.PatientsHAPITenant(),
		plataan.PatientsHAPITenant(),
		nvi.HAPITenant(),
		lrza.HAPITenant(),
	} {
		var bundle fhir.Bundle
		err := tenant.FHIRClient(h.HAPIBaseURL).SearchWithContext(t.Context(), "Patient", url.Values{"_count": {"1"}}, &bundle)
		require.NoErrorf(t, err, "tenant %s should still resolve after ResetGlobal", tenant.Name)
	}
}

// TestResetGlobal_LeavesTheDirectoryAsSeeded is the regression guard for a reset
// publishing addresses the seed never published.
//
// The FHIR and authorization server addresses in the central addressing
// directory depend on the deployment, which configures them on the seed alone,
// through the SEED_* variables. The Reset button runs ResetGlobal in the
// sandbox, which does not have them, so reloading the directory there would
// replace the deployment's addresses with the localhost defaults, and the next
// LRZA sync would copy those into the query directory the sandbox resolves from.
func TestResetGlobal_LeavesTheDirectoryAsSeeded(t *testing.T) {
	seeded := map[string]string{
		sunflower.EndpointAddressEnvVar:     "http://pep-zonnebloem.seeded.test/fhir",
		sunflower.AuthorizationServerEnvVar: "https://knooppunt.seeded.test/nuts/oauth2/00000020",
		plataan.EndpointAddressEnvVar:       "http://pep-plataan.seeded.test/fhir",
		plataan.AuthorizationServerEnvVar:   "https://knooppunt.seeded.test/nuts/oauth2/00000010",
	}
	for name, address := range seeded {
		t.Setenv(name, address)
	}
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	// The sandbox's environment, which has none of the seed's addresses.
	for name := range seeded {
		t.Setenv(name, "")
	}
	require.NoError(t, vectors.ResetGlobal(t.Context(), sandboxTarget(t, h)))

	for _, want := range []struct {
		endpoint string
		address  string
	}{
		{"f8a9c2d1-4567-489a-bcde-123456789abc", seeded[sunflower.EndpointAddressEnvVar]},
		{"3c1f0b6e-2d84-4a15-9f77-6b0e2a5c8d31", seeded[sunflower.AuthorizationServerEnvVar]},
		{"cb75e784-b658-5a2f-acd7-6d513f9b0b43", seeded[plataan.EndpointAddressEnvVar]},
		{"7f2a6c94-51db-4e33-8a0c-9d4e17b3f605", seeded[plataan.AuthorizationServerEnvVar]},
	} {
		var endpoint fhir.Endpoint
		require.NoError(t, h.LRZAOperator.ReadWithContext(t.Context(), "Endpoint/"+want.endpoint, &endpoint))
		assert.Equalf(t, want.address, endpoint.Address,
			"Endpoint/%s in the addressing directory must keep the address the seed published", want.endpoint)
	}
}

// TestResetGlobal_RemovesUserCreatedRecordsAndRestoresFixtures covers the other
// half of the reset contract: records created during a demo have random ids that
// a fixed-id re-seed cannot overwrite, so the reset must delete them, while the
// seeded fixtures come back.
func TestResetGlobal_RemovesUserCreatedRecordsAndRestoresFixtures(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	zonnebloem := sunflower.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL)
	anna := pool.Patients()[0]

	// Simulate demo drift: a user-created record (random id) plus a deleted fixture.
	// The marker references the pool Patient, as a record created during a real
	// demo would, and is deliberately of a type the reset does not enumerate
	// (Procedure). HAPI refuses to delete a still-referenced resource, so without
	// a cascading delete this blocks the Patient and fails the whole reset — the
	// exact 500 seen in docker compose.
	var created fhir.Procedure
	require.NoError(t, zonnebloem.CreateWithContext(t.Context(), fhir.Procedure{
		Status:  fhir.EventStatusCompleted,
		Code:    &fhir.CodeableConcept{Text: to.Ptr("user-created marker")},
		Subject: fhir.Reference{Reference: to.Ptr("Patient/" + anna.ZonnebloemPatientID)},
	}, &created))
	require.NotNil(t, created.Id, "precondition: the marker got a server-assigned id")
	deleteSeededAllergy(t, h, anna)

	require.NoError(t, vectors.ResetGlobal(t.Context(), sandboxTarget(t, h)))

	// The user-created record is gone (cascaded away with the Patient it hung off)...
	var gone fhir.Procedure
	err := zonnebloem.ReadWithContext(t.Context(), "Procedure/"+*created.Id, &gone)
	require.Error(t, err, "user-created marker %s should be removed by ResetGlobal", *created.Id)

	// ...and the deleted fixture is restored, along with the pool patient itself.
	requireSeededAllergyRestored(t, h, anna)
	var patient fhir.Patient
	require.NoError(t, zonnebloem.ReadWithContext(t.Context(), "Patient/"+anna.ZonnebloemPatientID, &patient))
	require.Equal(t, anna.BSN, *patient.Identifier[0].Value)

	// The reset cleared both patient tenants, so these are back only if it
	// reloaded the other two fixture sets as well.
	var own fhir.Patient
	require.NoError(t, zonnebloem.ReadWithContext(t.Context(), "Patient/"+*sunflower.Patients()[0].Id, &own),
		"De Zonnebloem's own patient must be restored")
	var hospitalSide fhir.Patient
	require.NoError(t, plataan.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL).ReadWithContext(
		t.Context(), "Patient/"+anna.PlataanPatientID, &hospitalSide),
		"De Plataan's side of the pool must be restored")
}

// The cleanup runs after restoration and does not skip it: a warning about a
// mock nobody can reach must not leave the dataset unrestored.
func TestResetGlobal_RestoresEvenWhenMitzCleanupFails(t *testing.T) {
	h := harness.Start(t)
	unreachable, err := url.Parse("http://127.0.0.1:1")
	require.NoError(t, err)

	// A shared patient and a deleted fixture first. Asserting only an untouched
	// registration afterwards cannot tell restoration from a reset that skipped
	// it: a cleanup returning its warning between clearing the tenants and
	// reloading them empties both stores and leaves that registration exactly
	// where it was.
	anna := pool.Patients()[0]
	sharePlataan(t, h, anna)
	deleteSeededAllergy(t, h, anna)

	target := sandboxTarget(t, h)
	target.MitzMockBaseURL = unreachable
	err = vectors.ResetGlobal(t.Context(), target)

	require.ErrorIs(t, err, vectors.ErrPartialReset)

	// Both halves of "restored", the reload and the unshare, because they are
	// separate steps and a cleanup that warned between them satisfies whichever
	// one is left unasserted.
	requireSeededAllergyRestored(t, h, anna, "the cleanup warning must not stand in for a dataset that was never restored")
	requireUnshared(t, h, anna)
	requireZonnebloemSeeded(t, h, anna, "the fixtures must be restored even when the optional cleanup warned")
}

// A reset must return every patient to the pool unshared, which is what its own
// notice tells the presenter it did. Nothing covered this before: the reset tests
// ran against a harness where nothing was ever shared, and the seed's earlier
// custodian-wide delete cleaned up De Plataan's side as a side effect, which
// narrowing that delete to the registering client removed.
func TestResetGlobal_UnsharesAPatientSharedDuringADemo(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	// Two patients, not one: a fix that unshared only the patient it was handed
	// would satisfy a single-patient assertion.
	for _, p := range pool.Patients()[:2] {
		sharePlataan(t, h, p)
	}

	require.NoError(t, vectors.ResetGlobal(t.Context(), sandboxTarget(t, h)))

	for _, p := range pool.Patients() {
		requireUnshared(t, h, p)
		// And the source side is still there, or the reset broke what E4 needs.
		requireZonnebloemSeeded(t, h, p)
	}
}

// The other half of "cleanup runs last": its warning must not stand in for a
// real failure above it. The test above cannot see this: an implementation that
// ran the cleanup first, kept its error, then restored while swallowing the
// restore errors, and returned the kept error would satisfy both of its
// assertions. Here restoration itself is broken, so a reset that returns
// ErrPartialReset is reporting a mock it could not reach over a dataset it could
// not restore.
func TestResetGlobal_ACleanupWarningDoesNotMaskARestoreFailure(t *testing.T) {
	h := harness.Start(t)
	unreachableMitz, err := url.Parse("http://127.0.0.1:1")
	require.NoError(t, err)
	unreachableHAPI, err := url.Parse("http://127.0.0.1:2/fhir")
	require.NoError(t, err)

	target := sandboxTarget(t, h)
	target.HAPIBaseURL, target.MitzMockBaseURL = unreachableHAPI, unreachableMitz
	err = vectors.ResetGlobal(t.Context(), target)

	require.Error(t, err, "a reset that cannot reach HAPI has failed, not warned")
	require.NotErrorIs(t, err, vectors.ErrPartialReset,
		"the restoration failure must surface as itself, not as a cleanup warning")
}

// A registration this cleanup cannot match must not be reported as a clean
// restore. The branch's own earlier seed wrote De Plataan under a different
// identifier system, and Compose reuses an unchanged HAPI container, so an
// upgraded stack still holds records the client-scoped delete cannot see.
func TestResetGlobal_ReportsPartialWhenAForeignClientRegistrationSurvives(t *testing.T) {
	h := harness.Start(t)
	anna := pool.Patients()[0]
	// Another client's registration for the same custodian and patient.
	sharePlataanAs(t, h, anna, "PLATAAN-EHR-legacy")

	err := vectors.ResetGlobal(t.Context(), sandboxTarget(t, h))

	require.ErrorIs(t, err, vectors.ErrPartialReset,
		"a patient still findable under De Plataan is not a restored dataset")
	require.Contains(t, err.Error(), anna.Key)
	// The rest of the restore still happened: the warning is not an early exit.
	requireZonnebloemSeeded(t, h, anna)
}

// The same for one patient.
func TestRecyclePatient_ReportsPartialWhenAForeignClientRegistrationSurvives(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	anna := pool.Patients()[0]
	sharePlataanAs(t, h, anna, "PLATAAN-EHR-legacy")

	err := vectors.RecyclePatient(t.Context(), sandboxTarget(t, h), anna.Key)

	require.ErrorIs(t, err, vectors.ErrPartialReset)
	require.Contains(t, err.Error(), anna.Key)
}

// The sandbox publishes under SANDBOX_NVI_CLIENT_ID when it is set, and the
// delete that cleans up is scoped to a client. A reset holding the compiled-in
// default while the app published under an override removes nothing and still
// reports that the dataset was restored, so the id has to travel with the target.
func TestResetGlobal_UnsharesUnderTheConfiguredClientID(t *testing.T) {
	h := harness.Start(t)
	const overrideClientID = "gf-sandbox-plataan-override"
	anna := pool.Patients()[0]
	sharePlataanAs(t, h, anna, overrideClientID)

	target := sandboxTarget(t, h)
	target.NVIClientID = overrideClientID
	require.NoError(t, vectors.ResetGlobal(t.Context(), target))

	requireUnshared(t, h, anna)
}

// Reset without a mock Mitz cannot clear consent subscriptions, and must say so:
// the base compose profile runs the sandbox with MITZMOCK_URL unset while the
// subscription still reaches Mitz through the Knooppunt, so a silent success is
// the cleanup button reporting a clean consent state it never touched.
func TestResetGlobal_WithoutAMockReportsPartialNotClean(t *testing.T) {
	h := harness.Start(t)
	target := sandboxTarget(t, h)
	target.MitzMockBaseURL = nil

	// Shared and with a fixture deleted first, so "restored" means something a
	// nil-only early return cannot satisfy.
	anna := pool.Patients()[0]
	sharePlataan(t, h, anna)
	deleteSeededAllergy(t, h, anna)

	err := vectors.ResetGlobal(t.Context(), target)

	require.ErrorIs(t, err, vectors.ErrPartialReset,
		"a reset that could not clear subscriptions must not report a clean dataset")

	// And the dataset was still restored: the warning is about the mock, not a
	// reason to skip the work.
	requireSeededAllergyRestored(t, h, anna)
	requireUnshared(t, h, anna)
	requireZonnebloemSeeded(t, h, anna)
}

// The same for recycle: its cleanup runs after the restore steps so a warning
// cannot stand in for a patient that was never restored, and that ordering has to
// be pinned or moving the cleanup to the front leaves every recycle test green.
func TestRecyclePatient_ACleanupWarningDoesNotMaskAFailedRestore(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	unreachable, err := url.Parse("http://127.0.0.1:1")
	require.NoError(t, err)

	anna := pool.Patients()[0]
	sharePlataan(t, h, anna)
	deleteSeededAllergy(t, h, anna)

	target := sandboxTarget(t, h)
	target.MitzMockBaseURL = unreachable
	err = vectors.RecyclePatient(t.Context(), target, anna.Key)

	require.ErrorIs(t, err, vectors.ErrPartialReset,
		"an uncleared subscription is a warning, not a failed recycle")
	requireSeededAllergyRestored(t, h, anna, "the warning must not stand in for a patient that was never restored")
	requireUnshared(t, h, anna)
}

// The client id has to reach recycle too, not only the global reset.
func TestRecyclePatient_UnsharesUnderTheConfiguredClientID(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	const overrideClientID = "gf-sandbox-plataan-override"
	anna := pool.Patients()[0]
	sharePlataanAs(t, h, anna, overrideClientID)

	target := sandboxTarget(t, h)
	target.NVIClientID = overrideClientID
	require.NoError(t, vectors.RecyclePatient(t.Context(), target, anna.Key))

	requireUnshared(t, h, anna)
}

// A recycled patient goes back to the pool unshared, and the consent subscription
// is part of that: left behind, the next share finds it instead of creating one.
// Scoped, because a recycle must not disturb a concurrent demo.
func TestRecyclePatient_ClearsOnlyThatPatientsSubscription(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	patients := pool.Patients()
	recycled, other := patients[0], patients[1]
	for _, p := range []pool.PoolPatient{recycled, other} {
		subscribeAtMock(t, h, p.BSN)
	}
	require.Len(t, h.MockMitzXACML.GetSubscriptions(), 2, "precondition: both patients are subscribed")

	require.NoError(t, vectors.RecyclePatient(t.Context(), sandboxTarget(t, h), recycled.Key))

	remaining := h.MockMitzXACML.GetSubscriptions()
	require.Len(t, remaining, 1, "recycle must clear the recycled patient's subscription")
	require.Contains(t, remaining[0].Criteria, "patientid="+other.BSN,
		"and must leave a concurrent demo's subscription alone")
}

// subscribeAtMock registers a De Plataan consent subscription straight at the
// mock, which is what the share flow ends up doing through the Knooppunt.
func subscribeAtMock(t *testing.T, h harness.Details, bsn string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"resourceType": "Subscription",
		"status":       "requested",
		"reason":       "OTV",
		"criteria": "Consent?_query=otv&patientid=" + bsn +
			"&providerid=" + plataan.URA + "&providertype=Z3",
		"channel": map[string]any{"type": "rest-hook"},
	})
	require.NoError(t, err)
	res, err := http.Post(h.MockMitzXACML.GetURL()+"/abonnementen/fhir/Subscription",
		"application/fhir+json", bytes.NewReader(body))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
}

func TestRecyclePatient_RestoresTargetLeavesOthersIntact(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))

	patients := pool.Patients()
	target, other := patients[0], patients[1]
	nviBaseURL := h.KnooppuntInternalBaseURL.JoinPath("nvi")

	// Simulate demo drift: remove the target's seeded Zonnebloem registration.
	// De Plataan's no longer exists to delete, since the pool no longer seeds it.
	require.NoError(t, nvi.DeleteForClient(t.Context(), nviBaseURL, zonnebloemURA(), target.BSN, pool.ZonnebloemClientID))
	before, err := nvi.ListsForCustodian(t.Context(), nviBaseURL, zonnebloemURA(), target.BSN)
	require.NoError(t, err)
	require.Empty(t, before, "precondition: the target's Zonnebloem registration is gone")

	require.NoError(t, vectors.RecyclePatient(t.Context(), sandboxTarget(t, h), target.Key))

	// The target is restored on the source side and unshared on Plataan's...
	requireZonnebloemSeeded(t, h, target)
	requireUnshared(t, h, target)

	// ...and another patient is untouched.
	requireZonnebloemSeeded(t, h, other)

	// The target's Plataan-side Patient resource is restored (by fixed id).
	plataanPatients := fhirclient.New(plataan.PatientsHAPITenant().BaseURL(h.HAPIBaseURL), http.DefaultClient, nil)
	var patient fhir.Patient
	require.NoError(t, plataanPatients.Read("Patient/"+target.PlataanPatientID, &patient))
	require.Equal(t, target.BSN, *patient.Identifier[0].Value)
}

// --- helpers ---

func invokeLRZAUpdate(t *testing.T, internalBaseURL *url.URL) {
	t.Helper()
	resp, err := http.Post(internalBaseURL.JoinPath("lrza/update").String(), "application/json", nil)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
}

func searchOrg(client fhirclient.Client, ura string) (*fhir.Organization, error) {
	var searchResult fhir.Bundle
	err := client.Search("Organization", url.Values{"identifier": []string{coding.URAOIDNamingSystem + "|" + ura}}, &searchResult)
	if err != nil {
		return nil, err
	}
	if len(searchResult.Entry) == 0 {
		return nil, nil
	}
	var organization fhir.Organization
	if err := json.Unmarshal(searchResult.Entry[0].Resource, &organization); err != nil {
		return nil, err
	}
	return &organization, nil
}

// createAllergy adds an allergy for the patient at De Zonnebloem, as the EHR
// does when tagged, and returns its server-assigned id.
func createAllergy(t *testing.T, h harness.Details, p pool.PoolPatient, tagged bool) string {
	t.Helper()
	allergy := fhir.AllergyIntolerance{
		Patient: fhir.Reference{Reference: to.Ptr("Patient/" + p.ZonnebloemPatientID)},
		Code:    &fhir.CodeableConcept{Text: to.Ptr("Pinda")},
		Note:    []fhir.Annotation{{Text: "Na pinda. DEMO-TEST-01"}},
	}
	if tagged {
		allergy.Meta = &fhir.Meta{Tag: []fhir.Coding{{
			System: to.Ptr(pool.UserCreatedTagSystem), Code: to.Ptr(pool.UserCreatedTagCode),
		}}}
	}
	var created fhir.AllergyIntolerance
	require.NoError(t, sunflower.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL).CreateWithContext(t.Context(), allergy, &created))
	require.NotNil(t, created.Id, "precondition: the allergy got a server-assigned id")
	return *created.Id
}

// allergyExists reports whether De Zonnebloem still holds the allergy.
func allergyExists(t *testing.T, h harness.Details, id string) bool {
	t.Helper()
	var allergy fhir.AllergyIntolerance
	return sunflower.PatientsHAPITenant().FHIRClient(h.HAPIBaseURL).ReadWithContext(
		t.Context(), "AllergyIntolerance/"+id, &allergy) == nil
}

// Recycle removes what was added to the patient's record in De Zonnebloem's EHR,
// which that EHR tags. Only tagged records, and only this patient's: an untagged
// record is not the sandbox's to remove, the seeded fixture must survive, and
// another patient may be in a running demo.
func TestRecyclePatient_RemovesThatPatientsUserCreatedRecords(t *testing.T) {
	h := harness.Start(t)
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	anna, bram := pool.Patients()[0], pool.Patients()[1]
	annaTagged := createAllergy(t, h, anna, true)
	annaUntagged := createAllergy(t, h, anna, false)
	bramTagged := createAllergy(t, h, bram, true)

	require.NoError(t, vectors.RecyclePatient(t.Context(), sandboxTarget(t, h), anna.Key))

	assert.False(t, allergyExists(t, h, annaTagged), "the record added for %s must be gone", anna.Key)
	assert.True(t, allergyExists(t, h, annaUntagged), "an untagged record is not the recycle's to remove")
	assert.True(t, allergyExists(t, h, bramTagged), "another patient's addition must survive")
	requireSeededAllergyRestored(t, h, anna, "the seeded allergy carries no tag and must stay")
}

func setConsentAtMock(t *testing.T, h harness.Details, bsn, decision string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, h.MockMitzXACML.GetURL()+"/mock/consent/"+bsn,
		strings.NewReader(`{"decision":"`+decision+`"}`))
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
}

func consentAtMock(t *testing.T, h harness.Details, bsn string) (decision string, overridden bool) {
	t.Helper()
	res, err := http.Get(h.MockMitzXACML.GetURL() + "/mock/consent/" + bsn)
	require.NoError(t, err)
	defer res.Body.Close()
	var body struct {
		Decision   string `json:"decision"`
		Overridden bool   `json:"overridden"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	return body.Decision, body.Overridden
}

func TestResetGlobal_RestoresTheConfiguredConsentAndReportsTheWatermark(t *testing.T) {
	h := harness.Start(t)
	h.MockMitzXACML.SetResponse("Deny", "No consent found") // a configured default other than Permit
	patients := pool.Patients()
	setConsentAtMock(t, h, patients[0].BSN, "Permit")
	setConsentAtMock(t, h, patients[1].BSN, "Permit")

	var reported []string
	var watermark time.Time
	target := sandboxTarget(t, h)
	target.OnMitzWatermark = func(bsn string, w time.Time) { reported, watermark = append(reported, bsn), w }

	require.NoError(t, vectors.ResetGlobal(t.Context(), target))

	for _, p := range patients[:2] {
		decision, overridden := consentAtMock(t, h, p.BSN)
		require.False(t, overridden)
		require.Equal(t, "Deny", decision, "the default is the configured one, not a hardcoded Permit")
	}
	require.Equal(t, []string{""}, reported, "one watermark, for the whole mock")
	require.False(t, watermark.IsZero())
}

func TestRecyclePatient_ClearsOnlyThatPatientsConsent(t *testing.T) {
	h := harness.Start(t)
	h.MockMitzXACML.SetResponse("Deny", "No consent found") // a configured default other than Permit
	require.NoError(t, vectors.SeedNVI(t.Context(), h.KnooppuntInternalBaseURL))
	patients := pool.Patients()
	recycled, other := patients[0], patients[1]
	setConsentAtMock(t, h, recycled.BSN, "Permit")
	setConsentAtMock(t, h, other.BSN, "Permit")

	var reported []string
	target := sandboxTarget(t, h)
	target.OnMitzWatermark = func(bsn string, _ time.Time) { reported = append(reported, bsn) }

	require.NoError(t, vectors.RecyclePatient(t.Context(), target, recycled.Key))

	decision, overridden := consentAtMock(t, h, recycled.BSN)
	require.False(t, overridden)
	require.Equal(t, "Deny", decision, "back to the configured default, not to a hardcoded Permit")
	decision, overridden = consentAtMock(t, h, other.BSN)
	require.True(t, overridden, "a concurrent demo's consent is left alone")
	require.Equal(t, "Permit", decision)
	require.Equal(t, []string{recycled.BSN}, reported)
}

// The two cleanups are independent. A mock that refuses the first must still be
// asked for the second, and the caller hears of both.
func TestResetGlobal_AttemptsTheConsentCleanupWhenTheSubscriptionCleanupFails(t *testing.T) {
	h := harness.Start(t)
	anna := pool.Patients()[0]
	setConsentAtMock(t, h, anna.BSN, "Deny")
	mock, err := url.Parse(h.MockMitzXACML.GetURL())
	require.NoError(t, err)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/abonnementen/") {
			http.Error(w, "subscriptions are down", http.StatusServiceUnavailable)
			return
		}
		httputil.NewSingleHostReverseProxy(mock).ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	target := sandboxTarget(t, h)
	target.MitzMockBaseURL = proxyURL

	err = vectors.ResetGlobal(t.Context(), target)

	require.ErrorIs(t, err, vectors.ErrPartialReset)
	require.ErrorContains(t, err, "503")
	_, overridden := consentAtMock(t, h, anna.BSN)
	require.False(t, overridden, "the consent cleanup ran although the subscription cleanup failed")
}

func TestResetGlobal_WithoutAMockReportsNoWatermark(t *testing.T) {
	h := harness.Start(t)
	called := false
	target := sandboxTarget(t, h)
	target.MitzMockBaseURL = nil
	target.OnMitzWatermark = func(string, time.Time) { called = true }

	err := vectors.ResetGlobal(t.Context(), target)

	require.ErrorIs(t, err, vectors.ErrPartialReset)
	require.False(t, called, "no mock answered, so there is no watermark to report")
}
