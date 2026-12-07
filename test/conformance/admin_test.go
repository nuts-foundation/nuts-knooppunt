package conformance

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/lib/coding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The AD requirements (ig/input/pagecontent/administration-directory.md): what remote Knooppunten read
// from the own mCSD Administration Directory (component/mcsd), and what component/mcsdadmin needs to
// manage it.

// history reads [base]/<type>/_history with params and follows the next links, as component/mcsd does.
// It returns the first page and all entries.
func (s *server) history(t *testing.T, resourceType string, params url.Values) (fhir.Bundle, []fhir.BundleEntry) {
	t.Helper()
	var first fhir.Bundle
	require.NoError(t, s.client.SearchWithContext(t.Context(), "", params, &first, fhirclient.AtPath(resourceType+"/_history")), "%s/_history?%s", resourceType, params.Encode())
	var entries []fhir.BundleEntry
	err := fhirclient.Paginate(t.Context(), s.client, first, func(page *fhir.Bundle) (bool, error) {
		entries = append(entries, page.Entry...)
		return true, nil
	})
	require.NoError(t, err, "paging %s/_history?%s", resourceType, params.Encode())
	return first, entries
}

// historyScenario is a sequence of changes in the Administration Directory, and the history read after it.
type historyScenario struct {
	since string
	// updated is created, then updated; deleted is created, then deleted. Both are Type/id.
	updated, deleted string
	// first is the first page of Organization/_history?_since=<since>; entries are all its pages.
	first   fhir.Bundle
	entries []fhir.BundleEntry
}

// runHistoryScenario writes an Organization and updates it, writes an Endpoint, writes a second
// Organization and deletes it, then reads the Organization history since before the first write.
func runHistoryScenario(t *testing.T) historyScenario {
	t.Helper()
	s := adminDirectory(t, true)
	manage := adminManagement(t, true)

	start, _ := s.history(t, "Organization", url.Values{"_count": {"1"}})
	require.NotNil(t, start.Meta, "Organization/_history has no Bundle.meta")
	require.NotNil(t, start.Meta.LastUpdated, "Organization/_history has no Bundle.meta.lastUpdated")
	scenario := historyScenario{since: *start.Meta.LastUpdated}

	scenario.updated = manage.create(t, organization("", ""))
	updated := organization(strings.TrimPrefix(scenario.updated, "Organization/"), "")
	updated["name"] = "Updated " + runID
	manage.put(t, scenario.updated, updated)
	manage.create(t, endpoint("", "", "conformance-"+newID()))
	scenario.deleted = manage.create(t, organization("", ""))
	require.NoError(t, manage.client.DeleteWithContext(t.Context(), scenario.deleted))

	scenario.first, scenario.entries = s.history(t, "Organization", url.Values{"_since": {scenario.since}, "_count": {"100"}})
	return scenario
}

// entryPath returns the Type/id an entry is about: from its resource, or else from its request URL.
func entryPath(t *testing.T, e fhir.BundleEntry) string {
	t.Helper()
	if e.Resource != nil {
		return ids(t, []fhir.BundleEntry{e})[0]
	}
	if e.Request != nil {
		return locationPath(e.Request.Url)
	}
	return ""
}

// entriesAbout returns the indexes of the entries about path, in order.
func entriesAbout(t *testing.T, entries []fhir.BundleEntry, path string) []int {
	t.Helper()
	var result []int
	for i, e := range entries {
		if entryPath(t, e) == path {
			result = append(result, i)
		}
	}
	return result
}

func Test_AD01_TypeHistorySinceNewestFirst(t *testing.T) {
	scenario := runHistoryScenario(t)
	s := adminDirectory(t, true)

	updated := entriesAbout(t, scenario.entries, scenario.updated)
	deleted := entriesAbout(t, scenario.entries, scenario.deleted)
	require.Len(t, updated, 2, "history entries of the created-then-updated Organization since %s", scenario.since)
	require.Len(t, deleted, 2, "history entries of the created-then-deleted Organization since %s", scenario.since)
	// Newest first: delete, create (deleted); then update, create (updated).
	assert.True(t, deleted[0] < deleted[1] && deleted[1] < updated[0] && updated[0] < updated[1], "history is not newest first: %s", mustJSON(entrySummary(t, scenario.entries)))
	assert.Equal(t, "Updated "+runID, str(decode(t, scenario.entries[updated[0]]), "name"), "the newest version comes first")

	require.NotNil(t, scenario.first.Meta, "Bundle.meta")
	require.NotNil(t, scenario.first.Meta.LastUpdated, "Bundle.meta.lastUpdated")
	// The next sync passes Bundle.meta.lastUpdated back as is.
	_, later := s.history(t, "Organization", url.Values{"_since": {*scenario.first.Meta.LastUpdated}, "_count": {"100"}})
	assert.Empty(t, entriesAbout(t, later, scenario.updated), "a change from before Bundle.meta.lastUpdated is returned again with _since=<that value>")

	page, _ := s.history(t, "Organization", url.Values{"_since": {scenario.since}, "_count": {"1"}})
	assert.LessOrEqual(t, len(page.Entry), 1, "_count=1")
}

// relativeHistoryURL is the request.url of a history entry: Type/id, optionally /_history/<version>, or
// Type for a create.
var relativeHistoryURL = regexp.MustCompile(`^[A-Z][A-Za-z]+(/[A-Za-z0-9\-.]{1,64}(/_history/[A-Za-z0-9\-.]{1,64})?)?$`)

func Test_AD02_HistoryEntriesHaveRequest(t *testing.T) {
	scenario := runHistoryScenario(t)
	for _, i := range slices.Concat(entriesAbout(t, scenario.entries, scenario.updated), entriesAbout(t, scenario.entries, scenario.deleted)) {
		e := scenario.entries[i]
		require.NotNil(t, e.FullUrl, "history entry %d has no fullUrl", i)
		require.NotNil(t, e.Request, "history entry %d has no request", i)
		assert.Regexp(t, relativeHistoryURL, e.Request.Url, "history entry %d: request.url must be relative", i)
		if e.Request.Method == fhir.HTTPVerbDELETE {
			assert.Nil(t, e.Resource, "the delete entry carries a resource")
			assert.Equal(t, scenario.deleted, locationPath(e.Request.Url), "request.url of the delete entry must name the resource")
		} else {
			assert.NotNil(t, e.Resource, "history entry %d (%s) has no resource", i, e.Request.Method.Code())
		}
	}
	deleted := entriesAbout(t, scenario.entries, scenario.deleted)
	require.NotEmpty(t, deleted)
	assert.Equal(t, fhir.HTTPVerbDELETE, scenario.entries[deleted[0]].Request.Method, "the newest entry of the deleted Organization")
}

func Test_AD03_SameFullURLAcrossVersions(t *testing.T) {
	scenario := runHistoryScenario(t)
	for _, path := range []string{scenario.updated, scenario.deleted} {
		var fullURLs []string
		for _, i := range entriesAbout(t, scenario.entries, path) {
			fullURLs = append(fullURLs, to(scenario.entries[i].FullUrl))
		}
		require.Len(t, fullURLs, 2, "history entries of %s", path)
		assert.Equal(t, fullURLs[0], fullURLs[1], "fullUrl of the versions of %s", path)
		assert.NotEmpty(t, fullURLs[0])
	}
}

func Test_AD04_TypeHistoryOnlyThatType(t *testing.T) {
	scenario := runHistoryScenario(t)
	// The scenario wrote an Endpoint too, which must not show up; its Organizations must.
	require.NotEmpty(t, entriesAbout(t, scenario.entries, scenario.updated), "Organization/_history misses the Organization written by the test")
	for i, e := range scenario.entries {
		assert.True(t, strings.HasPrefix(entryPath(t, e), "Organization/"), "Organization/_history entry %d is about %s", i, entryPath(t, e))
	}
}

func Test_AD05_OrganizationSearchWithPaging(t *testing.T) {
	s := adminDirectory(t, false)
	first := s.search(t, "Organization", url.Values{"_count": {"100"}})
	assert.LessOrEqual(t, len(first.Entry), 100, "_count=100")
	// As component/mcsd reads every Organization to build the parent organization map.
	s.searchAll(t, "Organization", url.Values{"_count": {"100"}})
}

func Test_ADM1_CRUDReturnsBody(t *testing.T) {
	s := adminManagement(t, true)

	// As component/mcsdadmin creates: no Prefer header, so it relies on the body coming back.
	var created fhir.Organization
	require.NoError(t, s.client.CreateWithContext(t.Context(), organization("", ""), &created))
	require.NotNil(t, created.Id, "the create response has no body with the resource's id")
	path := "Organization/" + *created.Id
	s.cleanup(t, path)

	update := organization(*created.Id, "")
	update["name"] = "Updated " + runID
	var updated fhir.Organization
	require.NoError(t, s.client.UpdateWithContext(t.Context(), path, update, &updated))
	require.NotNil(t, updated.Name, "the update response has no body")
	assert.Equal(t, "Updated "+runID, *updated.Name)

	var read fhir.Organization
	require.NoError(t, s.client.ReadWithContext(t.Context(), path, &read))
	assert.Equal(t, "Updated "+runID, to(read.Name))

	require.NoError(t, s.client.DeleteWithContext(t.Context(), path))
	var status int
	_ = s.client.ReadWithContext(t.Context(), path, &read, fhirclient.ResponseStatusCode(&status))
	assert.Contains(t, []int{http.StatusNotFound, http.StatusGone}, status, "read after delete")
}

func Test_ADM2_PostSearch(t *testing.T) {
	s := adminManagement(t, true)
	identifier := testIdentifier()
	path := s.create(t, organization("", ""))
	org := organization(strings.TrimPrefix(path, "Organization/"), "")
	org["identifier"] = []any{identifier}
	s.put(t, path, org)

	// fhirutil.ClientConfig searches by POST [base]/Organization/_search.
	bundle := s.search(t, "Organization", url.Values{"identifier": {identifier["system"].(string) + "|" + identifier["value"].(string)}})
	assert.Equal(t, []string{path}, ids(t, bundle.Entry))
}

func Test_ADM3_OffsetPagingWithTotal(t *testing.T) {
	s := adminManagement(t, true)
	identifier := testIdentifier()
	var paths []string
	for range 3 {
		res := organization("", "")
		res["identifier"] = []any{identifier}
		paths = append(paths, s.create(t, res))
	}

	// As component/mcsdadmin requests page 2 of size 1.
	bundle := s.search(t, "Organization", url.Values{
		"identifier":      {identifier["system"].(string) + "|" + identifier["value"].(string)},
		"_count":          {"1"},
		"_total":          {"accurate"},
		"_getpagesoffset": {"1"},
	})
	require.NotNil(t, bundle.Total, "Bundle.total with _total=accurate")
	assert.Equal(t, 3, *bundle.Total)
	require.Len(t, bundle.Entry, 1)
	assert.Contains(t, paths, ids(t, bundle.Entry)[0])
	first := s.search(t, "Organization", url.Values{
		"identifier": {identifier["system"].(string) + "|" + identifier["value"].(string)},
		"_count":     {"1"},
		"_total":     {"accurate"},
	})
	require.Len(t, first.Entry, 1)
	assert.NotEqual(t, ids(t, first.Entry), ids(t, bundle.Entry), "_getpagesoffset=1 returns the first page again")
}

func Test_ADM4_ReferencesByIdentifierOnly(t *testing.T) {
	s := adminManagement(t, true)
	ura := resource{"system": coding.URANamingSystem, "value": "00000001"}

	ep := endpoint("", "", "conformance-"+newID())
	ep["managingOrganization"] = resource{"type": "Organization", "identifier": ura}
	s.create(t, ep)

	s.create(t, resource{
		"resourceType": "PractitionerRole",
		"active":       true,
		"practitioner": resource{"type": "Practitioner", "identifier": resource{"system": "http://fhir.nl/fhir/NamingSystem/uzi-nr-pers", "value": "000000000"}},
		"organization": resource{"type": "Organization", "identifier": ura},
	})
}

// entrySummary describes history entries for an assertion message.
func entrySummary(t *testing.T, entries []fhir.BundleEntry) []string {
	var result []string
	for _, e := range entries {
		method := ""
		if e.Request != nil {
			method = e.Request.Method.Code()
		}
		result = append(result, method+" "+entryPath(t, e))
	}
	return result
}
