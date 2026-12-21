package conformance

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/lib/coding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// The PIP requirements (ig/input/pagecontent/pip.md): what component/pdp reads from the Policy
// Information Point.

// testBSN passes the elfproef, as a real BSN does.
const testBSN = "999999990"

// pipTimeout is how long the PDP waits for a resource read (component/pdp/pip.go).
const pipTimeout = 10 * time.Second

func envOrSkip(t *testing.T, env string) string {
	t.Helper()
	value := os.Getenv(env)
	if value == "" {
		t.Skipf("set %s, or %s=true so the test writes its own data", env, envWrite)
	}
	return value
}

// pipPatient returns a Patient with a BSN and a name, so a test can see that _elements leaves the name out.
func pipPatient() resource {
	return resource{
		"resourceType": "Patient",
		"identifier": []any{
			resource{"system": coding.BSNNamingSystem, "value": testBSN},
			testIdentifier(),
		},
		"name": []any{resource{"family": "Conformance", "given": []any{"Test"}}},
	}
}

// consent returns an implied-consent Consent as the PDP evaluates it, about the given Patient (Type/id).
func consent(patient string) resource {
	ura := func(value string) resource {
		return resource{"identifier": resource{"system": coding.URANamingSystem, "value": value}}
	}
	return resource{
		"resourceType": "Consent",
		"status":       "active",
		"scope":        resource{"coding": []any{resource{"system": "http://terminology.hl7.org/CodeSystem/consentscope", "code": "patient-privacy"}}},
		"category":     []any{resource{"coding": []any{resource{"system": "http://loinc.org", "code": "59284-0"}}}},
		"patient":      resource{"reference": patient},
		"organization": []any{ura("00000020")},
		"policyRule":   resource{"coding": []any{resource{"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "OPTIN"}}},
		"provision": resource{
			"type":   "permit",
			"actor":  []any{resource{"role": resource{"coding": []any{resource{"system": "http://terminology.hl7.org/CodeSystem/v3-ParticipationType", "code": "PRCP"}}}, "reference": ura("00000010")}},
			"action": []any{resource{"coding": []any{resource{"system": "http://terminology.hl7.org/CodeSystem/consentaction", "code": "access"}}}},
			"data":   []any{resource{"meaning": "related", "reference": resource{"reference": patient}}},
		},
	}
}

// pipPatientID returns a Patient (Type/id) to read: one the test writes, or the configured one.
func pipPatientID(t *testing.T, s *server) string {
	t.Helper()
	if s.write {
		return s.create(t, pipPatient())
	}
	return "Patient/" + strings.TrimPrefix(envOrSkip(t, envPIPPatientID), "Patient/")
}

func Test_PIP01_PatientBSNWithElements(t *testing.T) {
	s := pipServer(t, false)
	patient := pipPatientID(t, s)

	// As component/pdp/pip.go reads it.
	var result struct {
		Identifier []fhir.Identifier `json:"identifier"`
		Name       []any             `json:"name"`
	}
	require.NoError(t, s.client.ReadWithContext(t.Context(), patient, &result, fhirclient.QueryParam("_elements", "identifier")))
	var bsns []fhir.Identifier
	for _, identifier := range result.Identifier {
		if identifier.System != nil && *identifier.System == coding.BSNNamingSystem {
			bsns = append(bsns, identifier)
		}
	}
	require.Len(t, bsns, 1, "BSN identifiers of %s", patient)
	require.NotNil(t, bsns[0].Value, "the BSN identifier has no value")
	assert.NotEmpty(t, *bsns[0].Value)
	if s.write {
		assert.Empty(t, result.Name, "_elements=identifier must leave the Patient's name out")
	}
}

func Test_PIP02_ConsentByDataWithPaging(t *testing.T) {
	s := pipServer(t, false)
	resourceType, params := consentSearch(t, s)
	if s.write {
		// Two matches, one per page: the PDP must follow the next link.
		params.Set("_count", "1")
	}
	// As component/pdp/pip.go searches.
	entries := s.searchAll(t, resourceType, params)
	if s.write {
		require.Len(t, entries, 2, "Consents with data=%s", params.Get("data"))
	} else {
		require.NotEmpty(t, entries, "Consents with data=%s (%s names a resource that Consents refer to)", params.Get("data"), envPIPConsentData)
	}
	for _, e := range entries {
		if e.Search != nil && e.Search.Mode != nil && *e.Search.Mode != fhir.SearchEntryModeMatch {
			continue
		}
		var res fhir.Consent
		require.NoError(t, json.Unmarshal(e.Resource, &res), "a match of a Consent search is not a Consent")
		found := false
		if res.Provision != nil {
			for _, data := range res.Provision.Data {
				if data.Reference.Reference != nil && strings.HasSuffix(*data.Reference.Reference, params.Get("data")) {
					found = true
				}
			}
		}
		assert.True(t, found, "Consent %s matched data=%s but has no such provision.data.reference", to(res.Id), params.Get("data"))
	}
}

func Test_PIP04_ReadTargetedResources(t *testing.T) {
	s := pipServer(t, false)
	var paths []string
	if s.write {
		patient := s.create(t, pipPatient())
		paths = append(paths, patient, s.create(t, consent(patient)))
	} else {
		reads := envOrSkip(t, envPIPReads)
		for _, path := range strings.Split(reads, ",") {
			paths = append(paths, strings.TrimSpace(path))
		}
	}
	for _, path := range paths {
		// As component/pdp/pip.go reads the resource content, within the PDP's timeout.
		ctx, cancel := context.WithTimeout(t.Context(), pipTimeout)
		var content map[string]any
		err := s.client.ReadWithContext(ctx, path, &content)
		cancel()
		require.NoError(t, err, "read %s within %s", path, pipTimeout)
		assert.Equal(t, strings.Split(path, "/")[0], content["resourceType"])
	}
}

func to(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
