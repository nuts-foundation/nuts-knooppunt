package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/google/uuid"
	"github.com/nuts-foundation/nuts-knooppunt/lib/fhirutil"
	"github.com/nuts-foundation/nuts-knooppunt/lib/httpclient"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The environment variables that configure the suite (see doc.go).
const (
	envQueryURL = "KNPT_CONFORMANCE_QUERY_URL"
	envAdminURL = "KNPT_CONFORMANCE_ADMIN_URL"
	envPIPURL   = "KNPT_CONFORMANCE_PIP_URL"
	envWrite    = "KNPT_CONFORMANCE_WRITE"
	// envPIPPatientID names an existing Patient for PIP-01 and PIP-04, for a PIP the suite may not write to.
	envPIPPatientID = "KNPT_CONFORMANCE_PIP_PATIENT_ID"
	// envPIPConsentData names an existing resource (Type/id) that Consents refer to, for PIP-02 on a PIP
	// the suite may not write to.
	envPIPConsentData = "KNPT_CONFORMANCE_PIP_CONSENT_DATA"
	// envPIPReads lists resources (Type/id, comma-separated) that inbound requests target, for PIP-04.
	envPIPReads = "KNPT_CONFORMANCE_PIP_READS"
	// envMCSDSync runs the Query Directory tests that only matter with the optional mCSD sync (mcsd.enabled).
	envMCSDSync = "KNPT_CONFORMANCE_MCSD_SYNC"
)

// The roles of the servers the Knooppunt calls, as named in the IG.
const (
	roleQuery = "QueryDirectory"
	roleAdmin = "AdministrationDirectory"
	rolePIP   = "PIP"
)

// runID makes every source URL and identifier this run writes unique, so runs never see each other's data.
var runID = uuid.NewString()

// sourceBase is the base URL of the (fictional) directory the test resources are said to come from. The
// Knooppunt sets meta.source to <directory base URL>/<type>/<id> (fhirutil.BuildSourceURL).
const sourceBase = "https://conformance.knooppunt.example/fhir"

// testSystem is the identifier system of the resources the suite writes.
const testSystem = "https://conformance.knooppunt.example/identifier"

// server is one FHIR server under test, in one role.
type server struct {
	role    string
	baseURL *url.URL
	// client is configured as the Knooppunt configures its client for this role.
	client fhirclient.Client
	// http is the HTTP client underneath, for the checks that need the raw response.
	http  *http.Client
	write bool
}

// mcsdSyncEnabled reports whether the Knooppunt under test runs the optional mCSD sync.
func mcsdSyncEnabled() bool {
	enabled, _ := strconv.ParseBool(os.Getenv(envMCSDSync))
	return enabled
}

// requireMCSDSync skips a test of a requirement that only applies with the mCSD sync.
func requireMCSDSync(t *testing.T) {
	t.Helper()
	if !mcsdSyncEnabled() {
		t.Skipf("only applies with the mCSD sync; set %s=true if you enable mcsd.enabled", envMCSDSync)
	}
}

func writeEnabled() bool {
	enabled, _ := strconv.ParseBool(os.Getenv(envWrite))
	return enabled
}

// newServer returns the server configured in env, with a client configured by config. It skips the test
// when the role isn't configured, or when the test writes and writing isn't enabled.
func newServer(t *testing.T, role, env string, config *fhirclient.Config, writes bool) *server {
	t.Helper()
	raw := os.Getenv(env)
	if raw == "" {
		t.Skipf("%s not set: %s not under test", env, role)
	}
	if writes && !writeEnabled() {
		t.Skipf("this test writes to the %s; set %s=true to run it (against an empty, dedicated tenant)", role, envWrite)
	}
	// As the Knooppunt parses its configuration: the base URL is used as given (GEN-02).
	baseURL, err := url.Parse(raw)
	require.NoError(t, err, "invalid %s", env)
	// The Knooppunt's clients for the query directory and the LRZA use these timeouts (GEN-08).
	httpClient := httpclient.New(httpclient.NewTransport(nil))
	return &server{
		role:    role,
		baseURL: baseURL,
		client:  fhirclient.New(baseURL, httpClient, config),
		http:    httpClient,
		write:   writeEnabled(),
	}
}

// queryDirectory is the local mCSD Query Directory, called as component/mcsd and component/lrza do.
func queryDirectory(t *testing.T, writes bool) *server {
	return newServer(t, roleQuery, envQueryURL, fhirutil.QueryDirectoryClientConfig(), writes)
}

// adminDirectory is the own mCSD Administration Directory, read as remote Knooppunten do (component/mcsd).
func adminDirectory(t *testing.T, writes bool) *server {
	return newServer(t, roleAdmin, envAdminURL, fhirutil.AdministrationDirectoryClientConfig(), writes)
}

// adminManagement is the own mCSD Administration Directory, managed as component/mcsdadmin does.
func adminManagement(t *testing.T, writes bool) *server {
	return newServer(t, roleAdmin, envAdminURL, fhirutil.ClientConfig(), writes)
}

// pipServer is the Policy Information Point, called as component/pdp does.
func pipServer(t *testing.T, writes bool) *server {
	return newServer(t, rolePIP, envPIPURL, fhirutil.PIPClientConfig(), writes)
}

// forEachServer runs test as a subtest for every configured role. The GEN requirements apply to all of
// them.
func forEachServer(t *testing.T, writes bool, test func(t *testing.T, s *server)) {
	t.Helper()
	roles := []struct {
		name string
		get  func(*testing.T, bool) *server
	}{
		{roleQuery, queryDirectory},
		{roleAdmin, adminDirectory},
		{rolePIP, pipServer},
	}
	for _, role := range roles {
		t.Run(role.name, func(t *testing.T) {
			test(t, role.get(t, writes))
		})
	}
}

// resource is a FHIR resource as JSON. The suite writes resources as maps, so it sends exactly what it
// means to and nothing a Go model adds.
type resource = map[string]any

// newID returns a client-assigned id, as the LRZA sync uses (a UUID).
func newID() string {
	return uuid.NewString()
}

// newSource returns a meta.source as the Knooppunt writes it, unique to this run.
func newSource(resourceType string) string {
	return sourceBase + "/" + runID + "/" + resourceType + "/" + uuid.NewString()
}

// testIdentifier returns an identifier unique to this run.
func testIdentifier() resource {
	return resource{"system": testSystem, "value": runID + "-" + uuid.NewString()}
}

// basic returns a Basic resource with meta.source set. Basic carries no required elements beyond code,
// so the GEN and QD tests use it where the resource type doesn't matter.
func basic(id, source string) resource {
	res := resource{
		"resourceType": "Basic",
		"code":         resource{"coding": []any{resource{"system": testSystem, "code": "conformance-test"}}},
		"identifier":   []any{testIdentifier()},
	}
	if id != "" {
		res["id"] = id
	}
	if source != "" {
		res["meta"] = resource{"source": source}
	}
	return res
}

// organization returns an Organization as an mCSD directory holds it.
func organization(id, source string) resource {
	res := resource{
		"resourceType": "Organization",
		"active":       true,
		"name":         "Conformance test organization " + runID,
		"identifier":   []any{testIdentifier()},
	}
	if id != "" {
		res["id"] = id
	}
	if source != "" {
		res["meta"] = resource{"source": source}
	}
	return res
}

// endpoint returns an active FHIR Endpoint with a unique name.
func endpoint(id, source, name string) resource {
	res := resource{
		"resourceType":   "Endpoint",
		"status":         "active",
		"name":           name,
		"connectionType": resource{"system": "http://terminology.hl7.org/CodeSystem/endpoint-connection-type", "code": "hl7-fhir-rest"},
		"payloadType":    []any{resource{"coding": []any{resource{"system": "http://terminology.hl7.org/CodeSystem/endpoint-payload-type", "code": "any"}}}},
		"address":        "https://conformance.knooppunt.example/fhir/" + uuid.NewString(),
	}
	if id != "" {
		res["id"] = id
	}
	if source != "" {
		res["meta"] = resource{"source": source}
	}
	return res
}

// entry is one transaction entry.
func entry(method fhir.HTTPVerb, requestURL string, res resource) fhir.BundleEntry {
	e := fhir.BundleEntry{Request: &fhir.BundleEntryRequest{Method: method, Url: requestURL}}
	if res != nil {
		data, err := json.Marshal(res)
		if err != nil {
			panic(err)
		}
		e.Resource = data
	}
	return e
}

// transaction posts a transaction to [base], as component/mcsd and component/lrza do.
func (s *server) transaction(t *testing.T, entries ...fhir.BundleEntry) (fhir.Bundle, error) {
	t.Helper()
	tx := fhir.Bundle{Type: fhir.BundleTypeTransaction, Entry: entries}
	var result fhir.Bundle
	err := s.client.CreateWithContext(t.Context(), tx, &result, fhirclient.AtPath("/"))
	return result, err
}

// put writes res at path (Type/id) with the role's client.
func (s *server) put(t *testing.T, path string, res resource) int {
	t.Helper()
	var status int
	require.NoError(t, s.client.UpdateWithContext(t.Context(), path, res, nil, fhirclient.ResponseStatusCode(&status)), "PUT %s", path)
	return status
}

// read reads path into a resource; the status is 0 when the request didn't get a response.
func (s *server) read(t *testing.T, path string) (resource, int, error) {
	t.Helper()
	var res resource
	var status int
	err := s.client.ReadWithContext(t.Context(), path, &res, fhirclient.ResponseStatusCode(&status))
	return res, status, err
}

// search searches with the role's client and returns the first page.
func (s *server) search(t *testing.T, resourceType string, params url.Values) fhir.Bundle {
	t.Helper()
	var bundle fhir.Bundle
	require.NoError(t, s.client.SearchWithContext(t.Context(), resourceType, params, &bundle), "search %s?%s", resourceType, params.Encode())
	return bundle
}

// searchAll searches with the role's client and follows the next links, as the Knooppunt does.
func (s *server) searchAll(t *testing.T, resourceType string, params url.Values) []fhir.BundleEntry {
	t.Helper()
	first := s.search(t, resourceType, params)
	var entries []fhir.BundleEntry
	err := fhirclient.Paginate(t.Context(), s.client, first, func(page *fhir.Bundle) (bool, error) {
		entries = append(entries, page.Entry...)
		return true, nil
	})
	require.NoError(t, err, "paging %s?%s", resourceType, params.Encode())
	return entries
}

// rawResponse is an HTTP response with its body read.
type rawResponse struct {
	status int
	header http.Header
	body   []byte
}

// json unmarshals the response body into a resource.
func (r rawResponse) resource(t *testing.T) resource {
	t.Helper()
	var res resource
	require.NoError(t, json.Unmarshal(r.body, &res), "response body is not JSON (status %d): %s", r.status, truncate(r.body))
	return res
}

// do sends a request to [base]/pathAndQuery exactly as given: the query isn't re-encoded. It is for the
// checks that need the raw request or response; everything else goes through the role's client.
func (s *server) do(t *testing.T, method, pathAndQuery string, body any, header http.Header) rawResponse {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(t.Context(), httpclient.DefaultRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(s.baseURL.String(), "/")+"/"+pathAndQuery, reader)
	require.NoError(t, err)
	req.Header.Set("Accept", fhirclient.FhirJsonMediaType)
	req.Header.Set("Cache-Control", "no-cache")
	if body != nil {
		req.Header.Set("Content-Type", fhirclient.FhirJsonMediaType)
	}
	for key, values := range header {
		req.Header[key] = values
	}
	resp, err := s.http.Do(req)
	require.NoError(t, err, "%s %s", method, pathAndQuery)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return rawResponse{status: resp.StatusCode, header: resp.Header, body: data}
}

// cleanup deletes the given resources (Type/id) when the test ends. It deletes them in reverse order, so a
// resource is deleted before the ones it references, and tries again for a resource whose delete failed:
// a server that enforces referential integrity on delete refuses to delete a resource that is still
// referenced. It uses plain deletes, nothing server-specific such as $expunge.
func (s *server) cleanup(t *testing.T, paths ...string) {
	t.Helper()
	if len(paths) == 0 {
		return
	}
	t.Cleanup(func() {
		remaining := append([]string(nil), paths...)
		for attempt := 0; attempt < 3 && len(remaining) > 0; attempt++ {
			var failed []string
			for i := len(remaining) - 1; i >= 0; i-- {
				path := remaining[i]
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				var status int
				err := s.client.DeleteWithContext(ctx, path, fhirclient.ResponseStatusCode(&status))
				cancel()
				if err != nil && status != http.StatusNotFound && status != http.StatusGone {
					failed = append([]string{path}, failed...)
				}
			}
			remaining = failed
		}
		if len(remaining) > 0 {
			t.Logf("cleanup: could not delete %v from the %s", remaining, s.role)
		}
	})
}

// locationPath returns Type/id from a transaction response location or Location header such as
// "Organization/123/_history/1" or "http://server/fhir/Organization/123/_history/1".
func locationPath(location string) string {
	parts := strings.Split(strings.Trim(location, "/"), "/")
	for i := len(parts) - 1; i >= 1; i-- {
		if parts[i] == "_history" {
			parts = parts[:i]
			break
		}
	}
	if len(parts) < 2 {
		return location
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// responseLocation returns the Type/id of a transaction response entry.
func responseLocation(t *testing.T, e fhir.BundleEntry) string {
	t.Helper()
	require.NotNil(t, e.Response, "transaction response entry has no response")
	require.NotNil(t, e.Response.Location, "transaction response entry has no location (status %s)", e.Response.Status)
	return locationPath(*e.Response.Location)
}

// statusCode returns the HTTP status code at the start of a transaction response status ("201 Created").
func statusCode(status string) int {
	code, _ := strconv.Atoi(strings.Fields(status + " ")[0])
	return code
}

// ids returns the Type/id of every resource in entries.
func ids(t *testing.T, entries []fhir.BundleEntry) []string {
	t.Helper()
	var result []string
	for _, e := range entries {
		if e.Resource == nil {
			continue
		}
		var res struct {
			ResourceType string `json:"resourceType"`
			ID           string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(e.Resource, &res))
		result = append(result, res.ResourceType+"/"+res.ID)
	}
	return result
}

// decode unmarshals a bundle entry's resource.
func decode(t *testing.T, e fhir.BundleEntry) resource {
	t.Helper()
	var res resource
	require.NoError(t, json.Unmarshal(e.Resource, &res))
	return res
}

// str returns the string at path in res, or "" if there is none.
func str(res resource, path ...string) string {
	var current any = res
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = m[key]
	}
	s, _ := current.(string)
	return s
}

func truncate(data []byte) string {
	const max = 500
	if len(data) > max {
		return string(data[:max]) + "…"
	}
	return string(data)
}

// bySource returns the search parameters that find the resources with the given meta.source.
func bySource(source string) url.Values {
	return url.Values{"_source": []string{source}}
}

// requireStatus2xx fails unless status is a 2xx.
func requireStatus2xx(t *testing.T, status int, msgAndArgs ...any) {
	t.Helper()
	require.True(t, status >= 200 && status < 300, fmt.Sprintf("expected a 2xx status, got %d. ", status)+fmt.Sprint(msgAndArgs...))
}
