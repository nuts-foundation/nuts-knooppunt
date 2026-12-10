package conformance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The QD requirements (ig/input/pagecontent/query-directory.md): what component/mcsd and component/lrza
// write to the local mCSD Query Directory, and what applications reading it rely on.

// placeholderExtension marks a resource HAPI FHIR created as the target of an unresolved reference.
const placeholderExtension = "http://hapifhir.io/fhir/StructureDefinition/resource-placeholder"

func Test_QD01_TransactionAtomicAndOrdered(t *testing.T) {
	s := queryDirectory(t, true)
	t.Run("responses in request order", func(t *testing.T) {
		// Mixed methods, as the LRZA sync sends them: a server that answers in the order it processes the
		// entries (e.g. deletes first) fails here, while the Knooppunt would miscount the outcomes.
		first, deleted, third := newID(), newID(), newID()
		s.cleanup(t, "Basic/"+first, "Basic/"+deleted, "Basic/"+third)
		s.put(t, "Basic/"+deleted, basic(deleted, newSource("Basic")))
		result, err := s.transaction(t,
			entry(fhir.HTTPVerbPUT, "Basic/"+first, basic(first, newSource("Basic"))),
			entry(fhir.HTTPVerbDELETE, "Basic/"+deleted, nil),
			entry(fhir.HTTPVerbPUT, "Basic/"+third, basic(third, newSource("Basic"))),
		)
		require.NoError(t, err)
		assert.Equal(t, fhir.BundleTypeTransactionResponse, result.Type)
		require.Len(t, result.Entry, 3, "one response entry per request entry")
		for i, e := range result.Entry {
			require.NotNil(t, e.Response, "entry %d has no response", i)
		}
		assert.Equal(t, 201, statusCode(result.Entry[0].Response.Status), "entry 0 (PUT): response.status")
		assert.Equal(t, "Basic/"+first, responseLocation(t, result.Entry[0]), "entry 0 answers another request")
		requireStatus2xx(t, statusCode(result.Entry[1].Response.Status), "entry 1 (DELETE): response.status")
		if location := result.Entry[1].Response.Location; location != nil {
			assert.Equal(t, "Basic/"+deleted, locationPath(*location), "entry 1 answers another request")
		}
		assert.Equal(t, 201, statusCode(result.Entry[2].Response.Status), "entry 2 (PUT): response.status")
		assert.Equal(t, "Basic/"+third, responseLocation(t, result.Entry[2]), "entry 2 answers another request")
	})
	t.Run("all or nothing", func(t *testing.T) {
		// The second entry fails only while the transaction runs: an update with a stale version.
		valid, existing := newID(), newID()
		s.cleanup(t, "Basic/"+valid, "Basic/"+existing)
		s.put(t, "Basic/"+existing, basic(existing, newSource("Basic")))
		s.put(t, "Basic/"+existing, basic(existing, newSource("Basic")))
		stale := entry(fhir.HTTPVerbPUT, "Basic/"+existing, basic(existing, newSource("Basic")))
		stale.Request.IfMatch = new(`W/"1"`)
		_, err := s.transaction(t, entry(fhir.HTTPVerbPUT, "Basic/"+valid, basic(valid, newSource("Basic"))), stale)
		require.Error(t, err, "a transaction with an update of a stale version must fail")
		_, status, _ := s.read(t, "Basic/"+valid)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusGone}, status, "the valid entry of a failed transaction must not be stored")
	})
}

// writeOrganizationWithUnresolvedEndpoint writes an Organization that references an Endpoint that doesn't
// exist, in a transaction as the LRZA sync writes it. It returns their ids.
func writeOrganizationWithUnresolvedEndpoint(t *testing.T, s *server) (organizationID, endpointID string, err error) {
	t.Helper()
	organizationID, endpointID = newID(), newID()
	org := organization(organizationID, newSource("Organization"))
	org["endpoint"] = []any{resource{"reference": "Endpoint/" + endpointID}}
	s.cleanup(t, "Endpoint/"+endpointID, "Organization/"+organizationID)
	_, err = s.transaction(t, entry(fhir.HTTPVerbPUT, "Organization/"+organizationID, org))
	return organizationID, endpointID, err
}

func Test_QD02_AcceptsUnresolvedReference(t *testing.T) {
	s := queryDirectory(t, true)
	_, _, err := writeOrganizationWithUnresolvedEndpoint(t, s)
	require.NoError(t, err, "a write with a reference to a resource that doesn't exist yet must be accepted")
}

func Test_QD03_ReferenceSearchableOnceTargetWritten(t *testing.T) {
	s := queryDirectory(t, true)
	organizationID, endpointID, err := writeOrganizationWithUnresolvedEndpoint(t, s)
	require.NoError(t, err, "QD-02")

	// The target arrives later, in its own transaction; the Organization isn't written again.
	name := "conformance-" + newID()
	_, err = s.transaction(t, entry(fhir.HTTPVerbPUT, "Endpoint/"+endpointID, endpoint(endpointID, newSource("Endpoint"), name)))
	require.NoError(t, err)

	t.Run("_include", func(t *testing.T) {
		bundle := s.search(t, "Organization", url.Values{"_id": {organizationID}, "_include": {"Organization:endpoint"}})
		var included resource
		for _, e := range bundle.Entry {
			if res := decode(t, e); str(res, "resourceType") == "Endpoint" {
				included = res
			}
		}
		require.NotNil(t, included, "Organization?_id=…&_include=Organization:endpoint does not include the Endpoint")
		assert.Equal(t, endpointID, str(included, "id"))
		assert.Equal(t, name, str(included, "name"), "the included Endpoint is not the version written later")
	})
	t.Run("chained search", func(t *testing.T) {
		bundle := s.search(t, "Organization", url.Values{"endpoint.name": {name}})
		assert.Equal(t, []string{"Organization/" + organizationID}, ids(t, bundle.Entry), "Organization?endpoint.name=…")
	})
}

func Test_QD04_PlaceholdersDistinguishable(t *testing.T) {
	s := queryDirectory(t, true)
	organizationID, endpointID, err := writeOrganizationWithUnresolvedEndpoint(t, s)
	require.NoError(t, err, "QD-02")

	t.Run("never matches a search on a required element", func(t *testing.T) {
		// A comma means OR: any status at all.
		bundle := s.search(t, "Endpoint", url.Values{"_id": {endpointID}, "status": {"active,suspended,error,off,entered-in-error,test"}})
		assert.Empty(t, bundle.Entry, "Endpoint?_id=<missing target>&status=… matches a placeholder")
	})
	t.Run("recognizable when read", func(t *testing.T) {
		res, status, _ := s.read(t, "Endpoint/"+endpointID)
		if status == http.StatusNotFound || status == http.StatusGone {
			return // no placeholder: nothing to tell apart
		}
		require.Equal(t, http.StatusOK, status)
		assertPlaceholder(t, res)
	})
	t.Run("recognizable when included", func(t *testing.T) {
		bundle := s.search(t, "Organization", url.Values{"_id": {organizationID}, "_include": {"Organization:endpoint"}})
		for _, e := range bundle.Entry {
			if res := decode(t, e); str(res, "resourceType") == "Endpoint" {
				assertPlaceholder(t, res)
			}
		}
	})
}

// assertPlaceholder asserts that a reader can tell res is a placeholder: it lacks the elements the
// profile requires. Which marker a server adds is server-specific, so the test only reports HAPI's.
func assertPlaceholder(t *testing.T, res resource) {
	t.Helper()
	assert.Empty(t, str(res, "status"), "a placeholder must not carry a required element such as Endpoint.status: %s", mustJSON(res))
	extensions, _ := res["extension"].([]any)
	for _, ext := range extensions {
		if m, ok := ext.(map[string]any); ok && m["url"] == placeholderExtension && m["valueBoolean"] == true {
			t.Logf("QD-04 (informative): the placeholder carries HAPI's %s extension", placeholderExtension)
		}
	}
}

func Test_QD05_UpdateAsCreateWithClientID(t *testing.T) {
	s := queryDirectory(t, true)
	id := newID()
	s.cleanup(t, "Basic/"+id)
	assert.Equal(t, http.StatusCreated, s.put(t, "Basic/"+id, basic(id, newSource("Basic"))), "PUT Basic/<new uuid>")
	assert.Equal(t, http.StatusOK, s.put(t, "Basic/"+id, basic(id, newSource("Basic"))), "PUT Basic/<existing uuid>")
}

func Test_QD07_MetaSourceStoredAndSearchable(t *testing.T) {
	requireMCSDSync(t)
	s := queryDirectory(t, true)
	id, source := newID(), newSource("Organization")
	s.cleanup(t, "Organization/"+id)
	s.put(t, "Organization/"+id, organization(id, source))

	res, status, err := s.read(t, "Organization/"+id)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, source, str(res, "meta", "source"), "meta.source must be stored exactly as sent")

	bundle := s.search(t, "Organization", bySource(source))
	assert.Equal(t, []string{"Organization/" + id}, ids(t, bundle.Entry), "Organization?_source=<meta.source>")
}

func Test_QD08_ConditionalUpdateBySource(t *testing.T) {
	requireMCSDSync(t)
	s := queryDirectory(t, true)
	source := newSource("Organization")
	conditional := "Organization?" + bySource(source).Encode()

	// No match: creates, with a server-assigned id (the body has none).
	result, err := s.transaction(t, entry(fhir.HTTPVerbPUT, conditional, organization("", source)))
	require.NoError(t, err)
	require.Len(t, result.Entry, 1)
	created := responseLocation(t, result.Entry[0])
	s.cleanup(t, created)
	assert.Equal(t, http.StatusCreated, statusCode(result.Entry[0].Response.Status), "conditional update without a match")

	// One match: updates that resource.
	updated := organization("", source)
	updated["name"] = "Updated " + runID
	result, err = s.transaction(t, entry(fhir.HTTPVerbPUT, conditional, updated))
	require.NoError(t, err)
	require.Len(t, result.Entry, 1)
	assert.Equal(t, http.StatusOK, statusCode(result.Entry[0].Response.Status), "conditional update with a match")
	assert.Equal(t, created, responseLocation(t, result.Entry[0]), "conditional update with a match must update the matching resource")

	bundle := s.search(t, "Organization", bySource(source))
	require.Equal(t, []string{created}, ids(t, bundle.Entry))
	assert.Equal(t, "Updated "+runID, str(decode(t, bundle.Entry[0]), "name"))
}

func Test_QD09_ConditionalDeleteBySource(t *testing.T) {
	requireMCSDSync(t)
	s := queryDirectory(t, true)
	t.Run("match", func(t *testing.T) {
		id, source := newID(), newSource("Organization")
		s.cleanup(t, "Organization/"+id)
		s.put(t, "Organization/"+id, organization(id, source))
		result, err := s.transaction(t, entry(fhir.HTTPVerbDELETE, "Organization?"+bySource(source).Encode(), nil))
		require.NoError(t, err)
		require.Len(t, result.Entry, 1)
		requireStatus2xx(t, statusCode(result.Entry[0].Response.Status), "conditional delete")
		assert.Empty(t, s.search(t, "Organization", bySource(source)).Entry, "deleted resource still found")
	})
	t.Run("no match", func(t *testing.T) {
		// A delete in the source directory of a resource the Knooppunt never copied: the transaction must
		// still succeed, or the whole sync fails.
		result, err := s.transaction(t, entry(fhir.HTTPVerbDELETE, "Organization?"+bySource(newSource("Organization")).Encode(), nil))
		require.NoError(t, err, "a conditional delete without a match must not fail the transaction")
		require.Len(t, result.Entry, 1)
		requireStatus2xx(t, statusCode(result.Entry[0].Response.Status), "conditional delete without a match")
	})
}

func Test_QD10_ConditionalReferenceBySource(t *testing.T) {
	requireMCSDSync(t)
	s := queryDirectory(t, true)
	t.Run("target exists", func(t *testing.T) {
		organizationID, organizationSource := newID(), newSource("Organization")
		s.cleanup(t, "Organization/"+organizationID)
		s.put(t, "Organization/"+organizationID, organization(organizationID, organizationSource))

		endpointSource := newSource("Endpoint")
		ep := endpoint("", endpointSource, "conformance-"+newID())
		ep["managingOrganization"] = resource{"reference": "Organization?" + bySource(organizationSource).Encode()}
		result, err := s.transaction(t, entry(fhir.HTTPVerbPUT, "Endpoint?"+bySource(endpointSource).Encode(), ep))
		require.NoError(t, err)
		require.Len(t, result.Entry, 1)
		endpointPath := responseLocation(t, result.Entry[0])
		s.cleanup(t, endpointPath)

		stored, _, err := s.read(t, endpointPath)
		require.NoError(t, err)
		assert.Equal(t, "Organization/"+organizationID, str(stored, "managingOrganization", "reference"), "the conditional reference must be resolved to the matching resource")
	})
	t.Run("target in the same transaction", func(t *testing.T) {
		// component/mcsd writes an Organization and the Endpoint that references it in one transaction.
		organizationSource, endpointSource := newSource("Organization"), newSource("Endpoint")
		ep := endpoint("", endpointSource, "conformance-"+newID())
		ep["managingOrganization"] = resource{"reference": "Organization?" + bySource(organizationSource).Encode()}
		result, err := s.transaction(t,
			entry(fhir.HTTPVerbPUT, "Organization?"+bySource(organizationSource).Encode(), organization("", organizationSource)),
			entry(fhir.HTTPVerbPUT, "Endpoint?"+bySource(endpointSource).Encode(), ep),
		)
		require.NoError(t, err)
		require.Len(t, result.Entry, 2)
		organizationPath, endpointPath := responseLocation(t, result.Entry[0]), responseLocation(t, result.Entry[1])
		s.cleanup(t, organizationPath, endpointPath)

		stored, _, err := s.read(t, endpointPath)
		require.NoError(t, err)
		assert.Equal(t, organizationPath, str(stored, "managingOrganization", "reference"), "the conditional reference must be resolved to the resource created in the same transaction")
	})
	t.Run("target later in the same transaction", func(t *testing.T) {
		// The order component/mcsd mostly writes: an Organization, whose endpoint reference it rewrote to a
		// conditional reference, before the Endpoint it refers to (defaultDirectoryResourceTypes).
		organizationSource, endpointSource := newSource("Organization"), newSource("Endpoint")
		org := organization("", organizationSource)
		org["endpoint"] = []any{resource{"reference": "Endpoint?" + bySource(endpointSource).Encode()}}
		result, err := s.transaction(t,
			entry(fhir.HTTPVerbPUT, "Organization?"+bySource(organizationSource).Encode(), org),
			entry(fhir.HTTPVerbPUT, "Endpoint?"+bySource(endpointSource).Encode(), endpoint("", endpointSource, "conformance-"+newID())),
		)
		require.NoError(t, err)
		require.Len(t, result.Entry, 2)
		organizationPath, endpointPath := responseLocation(t, result.Entry[0]), responseLocation(t, result.Entry[1])
		s.cleanup(t, endpointPath, organizationPath)

		stored, _, err := s.read(t, organizationPath)
		require.NoError(t, err)
		endpoints, _ := stored["endpoint"].([]any)
		require.Len(t, endpoints, 1, "Organization.endpoint")
		reference := str(endpoints[0].(map[string]any), "reference")
		if reference != endpointPath {
			s.cleanup(t, reference)
		}
		assert.Equal(t, endpointPath, reference, "the conditional reference must be resolved to the resource a later entry of the same transaction creates")
	})
	t.Run("no target", func(t *testing.T) {
		// What the server does here isn't a requirement yet (open question 1 of the IG): the test reports it.
		organizationSource, endpointSource := newSource("Organization"), newSource("Endpoint")
		ep := endpoint("", endpointSource, "conformance-"+newID())
		ep["managingOrganization"] = resource{"reference": "Organization?" + bySource(organizationSource).Encode()}
		result, err := s.transaction(t, entry(fhir.HTTPVerbPUT, "Endpoint?"+bySource(endpointSource).Encode(), ep))
		if err != nil {
			t.Logf("QD-10 (informative): a conditional reference without a match fails the transaction: %v", err)
			return
		}
		require.Len(t, result.Entry, 1)
		endpointPath := responseLocation(t, result.Entry[0])
		s.cleanup(t, endpointPath)
		stored, _, _ := s.read(t, endpointPath)
		reference := str(stored, "managingOrganization", "reference")
		t.Logf("QD-10 (informative): a conditional reference without a match is stored as %q", reference)

		// The target arrives later, as the next sync writes it.
		result, err = s.transaction(t, entry(fhir.HTTPVerbPUT, "Organization?"+bySource(organizationSource).Encode(), organization("", organizationSource)))
		require.NoError(t, err)
		require.Len(t, result.Entry, 1)
		organizationPath := responseLocation(t, result.Entry[0])
		s.cleanup(t, organizationPath)
		if reference != "" && reference != organizationPath {
			s.cleanup(t, reference)
		}
		if reference == organizationPath {
			t.Logf("QD-10 (informative): the later write of the target fills in %s, so the reference resolves", reference)
		} else {
			t.Logf("QD-10 (informative): the later write of the target creates %s; the Endpoint still refers to %q, so the reference stays unresolved", organizationPath, reference)
		}
	})
}

func Test_QD11_DeleteMissingSucceeds(t *testing.T) {
	s := queryDirectory(t, true)
	t.Run("direct", func(t *testing.T) {
		resp := s.do(t, http.MethodDelete, "Basic/"+newID(), nil, nil)
		requireStatus2xx(t, resp.status, "DELETE Basic/<unknown id>: ", truncate(resp.body))
	})
	t.Run("in a transaction", func(t *testing.T) {
		result, err := s.transaction(t, entry(fhir.HTTPVerbDELETE, "Basic/"+newID(), nil))
		require.NoError(t, err)
		require.Len(t, result.Entry, 1)
		requireStatus2xx(t, statusCode(result.Entry[0].Response.Status), "DELETE Basic/<unknown id> in a transaction")
	})
}

func Test_QD12_ServerAssignedIDs(t *testing.T) {
	requireMCSDSync(t)
	s := queryDirectory(t, true)
	t.Run("create", func(t *testing.T) {
		path := s.create(t, basic("", newSource("Basic")))
		assert.True(t, strings.HasPrefix(path, "Basic/") && len(path) > len("Basic/"), "created %q", path)
	})
	t.Run("conditional update without a match", func(t *testing.T) {
		source := newSource("Basic")
		result, err := s.transaction(t, entry(fhir.HTTPVerbPUT, "Basic?"+bySource(source).Encode(), basic("", source)))
		require.NoError(t, err)
		require.Len(t, result.Entry, 1)
		path := responseLocation(t, result.Entry[0])
		s.cleanup(t, path)
		_, status, err := s.read(t, path)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, status)
	})
}

func Test_QD13_ReadDeletedAndUnknown(t *testing.T) {
	s := queryDirectory(t, true)
	id := newID()
	s.cleanup(t, "Basic/"+id)
	s.put(t, "Basic/"+id, basic(id, newSource("Basic")))
	require.NoError(t, s.client.DeleteWithContext(t.Context(), "Basic/"+id))

	_, status, _ := s.read(t, "Basic/"+id)
	assert.Equal(t, http.StatusGone, status, "read of a deleted resource")
	_, status, _ = s.read(t, "Basic/"+newID())
	assert.Equal(t, http.StatusNotFound, status, "read of an unknown resource")
}

// The LRZA sync state, as component/lrza/syncstate.go writes it.
const (
	syncStateCodeSystem   = "http://nuts-foundation.github.io/nuts-knooppunt/CodeSystem/lrza"
	syncStateExtensionURL = "http://nuts-foundation.github.io/nuts-knooppunt/StructureDefinition/lrza-synced-up-to"
)

func Test_QD14_SyncStateBasic(t *testing.T) {
	s := queryDirectory(t, true)
	id := newID()
	s.cleanup(t, "Basic/"+id)
	// A code of this run's own, so the conditional delete below can't touch a real sync state.
	code := "sync-state-" + runID
	syncedUpTo := time.Now().UTC().Truncate(time.Microsecond)
	s.put(t, "Basic/"+id, resource{
		"resourceType": "Basic",
		"id":           id,
		"meta":         resource{"source": "http://nuts-foundation.github.io/nuts-knooppunt/lrza"},
		"code":         resource{"coding": []any{resource{"system": syncStateCodeSystem, "code": code}}},
		"extension":    []any{resource{"url": syncStateExtensionURL, "valueInstant": syncedUpTo.Format(time.RFC3339Nano)}},
	})

	res, _, err := s.read(t, "Basic/"+id)
	require.NoError(t, err)
	extensions, _ := res["extension"].([]any)
	require.Len(t, extensions, 1, "extensions of the sync state")
	stored, err := time.Parse(time.RFC3339Nano, str(extensions[0].(map[string]any), "valueInstant"))
	require.NoError(t, err, "the stored valueInstant must parse as RFC 3339")
	// A server may store an instant with millisecond precision; the sync then reads a few changes again.
	assert.WithinDuration(t, syncedUpTo, stored, time.Millisecond, "stored valueInstant")

	resp := s.do(t, http.MethodDelete, "Basic?"+url.Values{"code": {syncStateCodeSystem + "|" + code}}.Encode(), nil, nil)
	requireStatus2xx(t, resp.status, "DELETE Basic?code=…: ", truncate(resp.body))
	_, status, _ := s.read(t, "Basic/"+id)
	assert.Contains(t, []int{http.StatusNotFound, http.StatusGone}, status, "the sync state is still there after DELETE Basic?code=…")
}

func Test_QD16_ResourceTypes(t *testing.T) {
	s := queryDirectory(t, false)
	for _, resourceType := range []string{"Organization", "Endpoint", "Location", "HealthcareService", "OrganizationAffiliation", "Basic", "PractitionerRole", "Practitioner"} {
		t.Run(resourceType, func(t *testing.T) {
			if resourceType == "PractitionerRole" || resourceType == "Practitioner" {
				// Only the mCSD sync writes these.
				requireMCSDSync(t)
			}
			s.search(t, resourceType, url.Values{"_count": {"1"}})
		})
	}
}
