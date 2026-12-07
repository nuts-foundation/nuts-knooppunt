package conformance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The GEN requirements apply to every server the Knooppunt calls (ig/input/pagecontent/general.md).

// probeType is the resource type each role's GEN tests use: one the role must support.
func probeType(role string) string {
	switch role {
	case rolePIP:
		return "Patient"
	case roleAdmin:
		return "Organization"
	default:
		return "Basic"
	}
}

// probeResource returns a resource of the role's probe type with the given identifier.
func probeResource(role string, identifier resource) resource {
	var res resource
	switch role {
	case rolePIP:
		res = resource{"resourceType": "Patient"}
	case roleAdmin:
		res = organization("", "")
	default:
		res = basic("", newSource("Basic"))
	}
	res["identifier"] = []any{identifier}
	return res
}

// create POSTs res with the role's client and registers its cleanup. It returns Type/id.
func (s *server) create(t *testing.T, res resource) string {
	t.Helper()
	var headers fhirclient.Headers
	var created resource
	require.NoError(t, s.client.CreateWithContext(t.Context(), res, &created, fhirclient.ResponseHeaders(&headers)), "create %s", res["resourceType"])
	path := ""
	if id := str(created, "id"); id != "" {
		path = res["resourceType"].(string) + "/" + id
	} else if location := headers.Get("Location"); location != "" {
		path = locationPath(location)
	}
	require.NotEmpty(t, path, "create %s returned neither a body with an id nor a Location", res["resourceType"])
	s.cleanup(t, path)
	return path
}

func Test_GEN01_R4JSON(t *testing.T) {
	forEachServer(t, false, func(t *testing.T, s *server) {
		resp := s.do(t, http.MethodGet, "metadata", nil, nil)
		require.Equal(t, http.StatusOK, resp.status, "GET [base]/metadata")
		assert.Contains(t, resp.header.Get("Content-Type"), "application/fhir+json", "Content-Type of a response to Accept: application/fhir+json")
		statement := resp.resource(t)
		assert.Equal(t, "CapabilityStatement", str(statement, "resourceType"))
		assert.Equal(t, "4.0.1", str(statement, "fhirVersion"), "fhirVersion")
	})
}

func Test_GEN02_NextLinkUnderBaseURL(t *testing.T) {
	forEachServer(t, false, func(t *testing.T, s *server) {
		resourceType, params := pagingSet(t, s)
		params.Set("_count", "1")
		first := s.search(t, resourceType, params)
		var next string
		for _, link := range first.Link {
			if link.Relation == "next" {
				next = link.Url
			}
		}
		if next == "" {
			if !s.write {
				t.Skipf("%s?%s has a single page; set %s=true so the test writes a second resource", resourceType, params.Encode(), envWrite)
			}
			require.Fail(t, "no next link", "%s?%s with two matches and _count=1 has no Bundle.link[next]", resourceType, params.Encode())
		}
		nextURL, err := url.Parse(next)
		require.NoError(t, err, "next link %q", next)
		assert.True(t, nextURL.IsAbs(), "next link %q is not absolute", next)
		// The prefix the Knooppunt's client checks (fhirclient.Paginate).
		base := s.client.Path().String()
		assert.True(t, strings.HasPrefix(next, base), "next link %q does not start with the base URL %s; the Knooppunt refuses it", next, base)
		// The Knooppunt's own paging, which refuses a next link outside the base URL.
		entries := s.searchAll(t, resourceType, params)
		assert.GreaterOrEqual(t, len(entries), 2, "following the next links")
	})
}

// pagingSet returns a search with at least two matches, writing them when writing is enabled.
func pagingSet(t *testing.T, s *server) (string, url.Values) {
	t.Helper()
	if s.role == rolePIP {
		return consentSearch(t, s)
	}
	resourceType := probeType(s.role)
	if !s.write {
		return resourceType, url.Values{}
	}
	identifier := testIdentifier()
	s.create(t, probeResource(s.role, identifier))
	s.create(t, probeResource(s.role, identifier))
	return resourceType, url.Values{"identifier": []string{identifier["system"].(string) + "|" + identifier["value"].(string)}}
}

func Test_GEN03_SearchByGET(t *testing.T) {
	forEachServer(t, false, func(t *testing.T, s *server) {
		query := "_count=1"
		if s.role == rolePIP {
			// The PIP is only searched for Consents (PIP-02).
			query = "data=Patient/" + newID()
		}
		resourceType := probeType(s.role)
		if s.role == rolePIP {
			resourceType = "Consent"
		}
		resp := s.do(t, http.MethodGet, resourceType+"?"+query, nil, nil)
		require.Equal(t, http.StatusOK, resp.status, "GET [base]/%s?%s: %s", resourceType, query, truncate(resp.body))
		bundle := resp.resource(t)
		assert.Equal(t, "Bundle", str(bundle, "resourceType"))
		assert.Equal(t, "searchset", str(bundle, "type"))
	})
}

func Test_GEN04_UnencodedPipeInTokenValue(t *testing.T) {
	forEachServer(t, false, func(t *testing.T, s *server) {
		// The value is sent as is: `|` not percent-encoded, as many EHR applications send it.
		query := probeType(s.role) + "?identifier=" + testSystem + "|" + runID
		resp := s.do(t, http.MethodGet, query, nil, nil)
		require.Equal(t, http.StatusOK, resp.status, "GET [base]/%s: %s", query, truncate(resp.body))
		assert.Equal(t, "Bundle", str(resp.resource(t), "resourceType"))
	})
}

func Test_GEN05_ErrorsCarryOperationOutcome(t *testing.T) {
	forEachServer(t, false, func(t *testing.T, s *server) {
		path := probeType(s.role) + "/" + newID()
		resp := s.do(t, http.MethodGet, path, nil, nil)
		require.True(t, resp.status >= 400 && resp.status < 500, "GET [base]/%s of an unknown resource: expected a 4xx, got %d", path, resp.status)
		assert.Equal(t, "OperationOutcome", str(resp.resource(t), "resourceType"), "body of a %d response", resp.status)

		// A 2xx with an OperationOutcome holding an error is an error to the Knooppunt's client.
		s.search(t, probeType(s.role), url.Values{"_count": []string{"1"}})
	})
}

func Test_GEN07_NoCacheDisablesSearchCache(t *testing.T) {
	// The Knooppunt sends Cache-Control: no-cache to the Administration Directory (component/mcsdadmin).
	s := adminManagement(t, true)
	identifier := testIdentifier()
	params := url.Values{"identifier": []string{identifier["system"].(string) + "|" + identifier["value"].(string)}}
	search := func() int {
		var bundle fhir.Bundle
		require.NoError(t, s.client.SearchWithContext(t.Context(), probeType(s.role), params, &bundle))
		return len(bundle.Entry)
	}
	require.Zero(t, search(), "search before the write")
	s.create(t, probeResource(s.role, identifier))
	assert.Equal(t, 1, search(), "the same search right after the write, with Cache-Control: no-cache, must not be served from a cache")
}

// consentSearch returns a Consent search for the PIP with at least two matches when writing is enabled:
// a Patient and two Consents about it.
func consentSearch(t *testing.T, s *server) (string, url.Values) {
	t.Helper()
	if !s.write {
		data := envOrSkip(t, envPIPConsentData)
		return "Consent", url.Values{"data": []string{data}}
	}
	patient := s.create(t, pipPatient())
	s.create(t, consent(patient))
	s.create(t, consent(patient))
	return "Consent", url.Values{"data": []string{patient}}
}

// mustJSON marshals v for an assertion message.
func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
