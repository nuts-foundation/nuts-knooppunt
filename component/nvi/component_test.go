package nvi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/api"
	"github.com/nuts-foundation/nuts-knooppunt/component/nvi/testdata"
	"github.com/nuts-foundation/nuts-knooppunt/component/pseudonymisation"
	"github.com/nuts-foundation/nuts-knooppunt/lib/coding"
	"github.com/nuts-foundation/nuts-knooppunt/lib/fhirapi"
	"github.com/nuts-foundation/nuts-knooppunt/lib/fhirutil"
	"github.com/nuts-foundation/nuts-knooppunt/lib/tenants"
	"github.com/nuts-foundation/nuts-knooppunt/lib/test"
	testUtil "github.com/nuts-foundation/nuts-knooppunt/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/caramel/to"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
	"go.uber.org/mock/gomock"
)

// searchParamFields splits a raw "key=value&key2=value2" query string (as used by the old
// searchParams test fields) into the individual pointer fields the generated Params structs
// bind query/form parameters into.
func searchParamFields(t *testing.T, raw string) (patient, subject, source, code *string, count *int) {
	t.Helper()
	values, err := url.ParseQuery(raw)
	require.NoError(t, err)
	get := func(key string) *string {
		if v := values.Get(key); v != "" {
			return to.Ptr(v)
		}
		return nil
	}
	if v := values.Get("_count"); v != "" {
		n, err := strconv.Atoi(v)
		require.NoError(t, err)
		count = &n
	}
	return get("patient:identifier"), get("subject:identifier"), get("source:identifier"), get("code"), count
}

// mustTenantID parses token the same way the generated parameter binder does at runtime (via
// tenants.ID.UnmarshalText), for tests that build a RequestObject directly and so bypass binding.
func mustTenantID(t *testing.T, token string) api.TenantID {
	t.Helper()
	var id tenants.ID
	require.NoError(t, id.UnmarshalText([]byte(token)))
	return id
}

var bsnIdentifier = fhir.Identifier{
	System: to.Ptr(coding.BSNNamingSystem),
	Value:  to.Ptr("123456789"),
}
var bsnTokenIdentifier = fhir.Identifier{
	System: to.Ptr(coding.BSNTransportTokenNamingSystem),
	Value:  to.Ptr("abcdefghi"),
}

func TestComponent_RegisterNVIListBundle(t *testing.T) {
	testCases := []struct {
		name                     string
		nviTransportError        error
		tenantID                 *string
		expectedStatus           int
		expectedOperationOutcome *fhir.OperationOutcome
	}{
		{
			name:           "registered at NVI",
			expectedStatus: http.StatusOK,
		},
		{
			name:              "NVI is down",
			nviTransportError: assert.AnError,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to register Bundle at NVI"),
					},
				},
			},
		},
		{
			name:           "custodian URA mismatch",
			expectedStatus: http.StatusBadRequest,
			tenantID:       to.Ptr(coding.URANamingSystem + "|99999999"),
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeInvalid,
						Diagnostics: to.Ptr("custodian extension URA (90000308) does not match tenant ID header (99999999)"),
					},
				},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// bundle-transaction.json has custodian URA "90000308", so the tenant ID must match.
			tenantURA := "90000308"
			tenantID := coding.URANamingSystem + "|" + tenantURA
			if testCase.tenantID != nil {
				tenantID = *testCase.tenantID
				identifier, err := fhirutil.TokenToIdentifier(*testCase.tenantID)
				if err == nil && identifier.Value != nil {
					tenantURA = *identifier.Value
				}
			}

			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, tenantURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
			nvi := &test.StubFHIRClient{
				Error: testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}
			bundle := testUtil.ParseJSON[fhir.Bundle](t, testdata.FS, "bundle-transaction.json")

			result, err := component.RegisterNVIListBundle(t.Context(), api.RegisterNVIListBundleRequestObject{
				Params: api.RegisterNVIListBundleParams{XTenantID: mustTenantID(t, tenantID)},
				Body:   &bundle,
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitRegisterNVIListBundleResponse(httpResponse))

			require.Equal(t, testCase.expectedStatus, httpResponse.Code)
			responseData, _ := io.ReadAll(httpResponse.Body)

			if testCase.expectedOperationOutcome != nil {
				var operationOutcome fhir.OperationOutcome
				err := json.Unmarshal(responseData, &operationOutcome)
				require.NoError(t, err)
				expectedJSON, _ := json.Marshal(testCase.expectedOperationOutcome)
				require.JSONEq(t, string(expectedJSON), string(responseData))
			}
			if testCase.expectedStatus == http.StatusOK {
				t.Run("assert BSNs are translated in List entries", func(t *testing.T) {
					require.Len(t, nvi.CreatedResources["List"], 1)
					actual := nvi.CreatedResources["List"][0]
					actualJSON, _ := json.Marshal(actual)
					var actualList fhir.List
					require.NoError(t, json.Unmarshal(actualJSON, &actualList))
					require.NotNil(t, actualList.Subject)
					require.NotNil(t, actualList.Subject.Identifier)
					assert.Equal(t, bsnTokenIdentifier, *actualList.Subject.Identifier)
				})
			}
		})
	}
}

func TestComponent_RegisterNVIList(t *testing.T) {
	// Each returns a fresh fhir.List (not a shared value/pointers): RegisterNVIList mutates its
	// input's nested Subject/Extension in place, so reusing one value across sub-tests would let
	// an earlier sub-test's mutation leak into a later one.
	newListResource := func() fhir.List {
		return fhir.List{
			Subject: &fhir.Reference{
				Identifier: &fhir.Identifier{System: bsnIdentifier.System, Value: bsnIdentifier.Value},
			},
		}
	}
	newListWithMatchingCustodian := func() fhir.List {
		return fhir.List{
			Extension: []fhir.Extension{
				{
					Url: coding.NVICustodianExtensionURL,
					ValueReference: &fhir.Reference{
						Identifier: &fhir.Identifier{
							System: to.Ptr(coding.URANamingSystem),
							Value:  to.Ptr("1"),
						},
					},
				},
			},
			Subject: &fhir.Reference{Identifier: &fhir.Identifier{System: bsnIdentifier.System, Value: bsnIdentifier.Value}},
		}
	}
	newListWithMismatchedCustodian := func() fhir.List {
		return fhir.List{
			Extension: []fhir.Extension{
				{
					Url: coding.NVICustodianExtensionURL,
					ValueReference: &fhir.Reference{
						Identifier: &fhir.Identifier{
							System: to.Ptr(coding.URANamingSystem),
							Value:  to.Ptr("99999999"),
						},
					},
				},
			},
			Subject: &fhir.Reference{Identifier: &fhir.Identifier{System: bsnIdentifier.System, Value: bsnIdentifier.Value}},
		}
	}

	testCases := []struct {
		name                     string
		nviTransportError        error
		requestBody              func() fhir.List
		tenantID                 *string
		expectedStatus           int
		expectedOperationOutcome *fhir.OperationOutcome
	}{
		{
			name:           "registered List at NVI",
			requestBody:    newListResource,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "custodian extension absent: gets populated from tenant header",
			requestBody:    newListResource,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "custodian extension matches tenant header",
			requestBody:    newListWithMatchingCustodian,
			expectedStatus: http.StatusOK,
		},
		{
			name:           "custodian extension does not match tenant header",
			requestBody:    newListWithMismatchedCustodian,
			expectedStatus: http.StatusBadRequest,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeInvalid,
						Diagnostics: to.Ptr("custodian extension URA (99999999) does not match tenant ID header (1)"),
					},
				},
			},
		},
		{
			name:              "NVI is down",
			nviTransportError: assert.AnError,
			requestBody:       newListResource,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to register List at NVI"),
					},
				},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tenantURA := "1"
			tenantID := coding.URANamingSystem + "|" + tenantURA
			if testCase.tenantID != nil {
				tenantID = *testCase.tenantID
				identifier, err := fhirutil.TokenToIdentifier(*testCase.tenantID)
				if err == nil && identifier.Value != nil {
					tenantURA = *identifier.Value
				}
			}

			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, tenantURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
			nvi := &test.StubFHIRClient{
				Error: testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}

			body := testCase.requestBody()
			result, err := component.RegisterNVIList(t.Context(), api.RegisterNVIListRequestObject{
				Params: api.RegisterNVIListParams{XTenantID: mustTenantID(t, tenantID)},
				Body:   &body,
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitRegisterNVIListResponse(httpResponse))

			require.Equal(t, testCase.expectedStatus, httpResponse.Code)
			responseData, _ := io.ReadAll(httpResponse.Body)

			if testCase.expectedOperationOutcome != nil {
				var operationOutcome fhir.OperationOutcome
				err := json.Unmarshal(responseData, &operationOutcome)
				require.NoError(t, err)
				expectedJSON, _ := json.Marshal(testCase.expectedOperationOutcome)
				require.JSONEq(t, string(expectedJSON), string(responseData))
			}
			if testCase.expectedStatus == http.StatusOK {
				t.Run("assert BSN is translated in List subject", func(t *testing.T) {
					require.Len(t, nvi.CreatedResources["List"], 1)
					actual := nvi.CreatedResources["List"][0]
					actualJSON, _ := json.Marshal(actual)
					var actualList fhir.List
					require.NoError(t, json.Unmarshal(actualJSON, &actualList))
					require.NotNil(t, actualList.Subject)
					require.NotNil(t, actualList.Subject.Identifier)
					assert.Equal(t, bsnTokenIdentifier, *actualList.Subject.Identifier)
				})
				t.Run("assert custodian extension is present with tenant URA", func(t *testing.T) {
					require.Len(t, nvi.CreatedResources["List"], 1)
					actual := nvi.CreatedResources["List"][0]
					actualJSON, _ := json.Marshal(actual)
					var actualList fhir.List
					require.NoError(t, json.Unmarshal(actualJSON, &actualList))
					var found bool
					for _, ext := range actualList.Extension {
						if ext.Url == coding.NVICustodianExtensionURL {
							require.NotNil(t, ext.ValueReference)
							require.NotNil(t, ext.ValueReference.Identifier)
							require.NotNil(t, ext.ValueReference.Identifier.Value)
							assert.Equal(t, tenantURA, *ext.ValueReference.Identifier.Value)
							found = true
						}
					}
					assert.True(t, found, "custodian extension should be present")
				})
			}
		})
	}
}

func TestNew(t *testing.T) {
	t.Run("missing baseurl", func(t *testing.T) {
		component, err := New(Config{Audience: "nvi"}, nil, nil)
		require.Error(t, err)
		assert.Nil(t, component)
		assert.Contains(t, err.Error(), "nvi.baseurl must be configured")
	})
	t.Run("does not modify the HTTP client from the provider", func(t *testing.T) {
		var requestCount atomic.Int32
		nviServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestCount.Add(1)
			w.Header().Set("Content-Type", "application/fhir+json")
			_, _ = w.Write([]byte(`{"resourceType":"List","id":"1"}`))
		}))
		t.Cleanup(nviServer.Close)
		transport := &http.Transport{}
		sharedClient := &http.Client{Transport: transport}
		component, err := New(Config{FHIRBaseURL: nviServer.URL, Audience: "nvi"}, func(_ context.Context, _ []string, _ string, _ string) (*http.Client, error) {
			return sharedClient, nil
		}, nil)
		require.NoError(t, err)

		for range 2 {
			_, err := component.readList(t.Context(), "1", "1")
			require.NoError(t, err)
		}

		assert.Equal(t, int32(2), requestCount.Load())
		assert.Same(t, transport, sharedClient.Transport)
	})
}

func TestComponent_GetNVIList(t *testing.T) {
	listResource := testUtil.ParseJSON[fhir.List](t, testdata.FS, "list-resource-tokenized.json")

	testCases := []struct {
		name                     string
		id                       string
		nviResources             []any
		nviTransportError        error
		expectedStatus           int
		expectedOperationOutcome *fhir.OperationOutcome
	}{
		{
			name:           "reads List from NVI",
			id:             *listResource.Id,
			nviResources:   []any{listResource},
			expectedStatus: http.StatusOK,
		},
		{
			name:              "NVI is down",
			id:                "some-id",
			nviTransportError: assert.AnError,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to read List at NVI"),
					},
				},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			const localURA = "1"
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			nvi := &test.StubFHIRClient{
				Resources: testCase.nviResources,
				Error:     testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}
			result, err := component.GetNVIList(t.Context(), api.GetNVIListRequestObject{
				Id:     testCase.id,
				Params: api.GetNVIListParams{XTenantID: mustTenantID(t, coding.URANamingSystem+"|"+localURA)},
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitGetNVIListResponse(httpResponse))

			require.Equal(t, testCase.expectedStatus, httpResponse.Code)
			responseData, _ := io.ReadAll(httpResponse.Body)

			if testCase.expectedOperationOutcome != nil {
				var operationOutcome fhir.OperationOutcome
				err := json.Unmarshal(responseData, &operationOutcome)
				require.NoError(t, err)
				expectedJSON, _ := json.Marshal(testCase.expectedOperationOutcome)
				require.JSONEq(t, string(expectedJSON), string(responseData))
			} else {
				var result fhir.List
				err := json.Unmarshal(responseData, &result)
				require.NoError(t, err)
				assert.Equal(t, testCase.id, *result.Id)
			}
		})
	}
}

func TestComponent_DeleteNVIList(t *testing.T) {
	testCases := []struct {
		name                     string
		id                       string
		nviTransportError        error
		expectedStatus           int
		expectedOperationOutcome *fhir.OperationOutcome
	}{
		{
			name:           "deletes List from NVI",
			id:             "list-001",
			expectedStatus: http.StatusNoContent,
		},
		{
			name:              "NVI is down",
			id:                "list-001",
			nviTransportError: assert.AnError,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to delete List at NVI"),
					},
				},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			const localURA = "1"
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			nvi := &test.StubFHIRClient{
				Error: testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}
			result, err := component.DeleteNVIList(t.Context(), api.DeleteNVIListRequestObject{
				Id:     testCase.id,
				Params: api.DeleteNVIListParams{XTenantID: mustTenantID(t, coding.URANamingSystem+"|"+localURA)},
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitDeleteNVIListResponse(httpResponse))

			require.Equal(t, testCase.expectedStatus, httpResponse.Code)
			if testCase.expectedOperationOutcome != nil {
				responseData, _ := io.ReadAll(httpResponse.Body)
				var operationOutcome fhir.OperationOutcome
				err := json.Unmarshal(responseData, &operationOutcome)
				require.NoError(t, err)
				expectedJSON, _ := json.Marshal(testCase.expectedOperationOutcome)
				require.JSONEq(t, string(expectedJSON), string(responseData))
			} else {
				assert.Equal(t, []string{"List/" + testCase.id}, nvi.Deletions)
			}
		})
	}
}

func TestComponent_DeleteNVIListsByParams(t *testing.T) {
	testCases := []struct {
		name                     string
		nviTransportError        error
		searchParams             string
		expectedStatus           int
		expectedDeletion         string
		expectedOperationOutcome *fhir.OperationOutcome
	}{
		{
			name:             "deletes by subject:identifier (BSN tokenized)",
			searchParams:     "subject:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value),
			expectedStatus:   http.StatusNoContent,
			expectedDeletion: "List?subject%3Aidentifier=http%3A%2F%2Fminvws.github.io%2Fgeneriekefuncties-docs%2FNamingSystem%2Fnvi-identifier%7Cabcdefghi",
		},
		{
			name:             "patient:identifier is mapped to subject:identifier",
			searchParams:     "patient:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value),
			expectedStatus:   http.StatusNoContent,
			expectedDeletion: "List?subject%3Aidentifier=http%3A%2F%2Fminvws.github.io%2Fgeneriekefuncties-docs%2FNamingSystem%2Fnvi-identifier%7Cabcdefghi",
		},
		{
			name:             "deletes by source:identifier (not tokenized)",
			searchParams:     "source:identifier=http%3A%2F%2Fexample.org%2Fdevice-identifiers%7CEHR-SYS-2024-001",
			expectedStatus:   http.StatusNoContent,
			expectedDeletion: "List?source%3Aidentifier=http%3A%2F%2Fexample.org%2Fdevice-identifiers%7CEHR-SYS-2024-001",
		},
		{
			name:           "missing identifier parameter",
			searchParams:   "_count=10",
			expectedStatus: http.StatusBadRequest,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeInvalid,
						Diagnostics: to.Ptr("at least one of patient:identifier, subject:identifier or source:identifier is required"),
					},
				},
			},
		},
		{
			name:              "NVI is down",
			searchParams:      "subject:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value),
			nviTransportError: assert.AnError,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to delete List at NVI"),
					},
				},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			const localURA = "1"
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, localURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
			nvi := &test.StubFHIRClient{
				Error: testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}
			patient, subject, source, _, _ := searchParamFields(t, testCase.searchParams)
			result, err := component.DeleteNVIListsByParams(t.Context(), api.DeleteNVIListsByParamsRequestObject{
				Params: api.DeleteNVIListsByParamsParams{
					XTenantID:         mustTenantID(t, coding.URANamingSystem+"|"+localURA),
					PatientIdentifier: patient,
					SubjectIdentifier: subject,
					SourceIdentifier:  source,
				},
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitDeleteNVIListsByParamsResponse(httpResponse))

			require.Equal(t, testCase.expectedStatus, httpResponse.Code)
			responseData, _ := io.ReadAll(httpResponse.Body)
			if testCase.expectedOperationOutcome != nil {
				var operationOutcome fhir.OperationOutcome
				err := json.Unmarshal(responseData, &operationOutcome)
				require.NoError(t, err)
				expectedJSON, _ := json.Marshal(testCase.expectedOperationOutcome)
				require.JSONEq(t, string(expectedJSON), string(responseData))
			} else {
				require.Len(t, nvi.Deletions, 1)
				assert.Equal(t, testCase.expectedDeletion, nvi.Deletions[0])
			}
		})
	}
}

type searchListsTestCase struct {
	name                     string
	nviResources             []any
	nviTransportError        error
	searchParams             string
	expectedStatus           int
	expectedEntries          int
	expectedOperationOutcome *fhir.OperationOutcome
	expectedSearch           string
}

// searchNVIListsTestCases is shared between TestComponent_SearchNVILists (GET, query parameters) and
// TestComponent_SearchNVIListsForm (POST, form-encoded body): both operations apply the exact same
// parameter rules and tokenization logic via SearchList.
func searchNVIListsTestCases(listResource fhir.List) []searchListsTestCase {
	return []searchListsTestCase{
		{
			name:            "searches at NVI",
			nviResources:    []any{listResource},
			expectedStatus:  http.StatusOK,
			expectedEntries: 1,
		},
		{
			name:           "missing identifier parameter",
			nviResources:   nil,
			searchParams:   "_count=10",
			expectedStatus: http.StatusBadRequest,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeInvalid,
						Diagnostics: to.Ptr("at least one of patient:identifier, subject:identifier or source:identifier is required"),
					},
				},
			},
		},
		{
			name:            "searches with subject:identifier",
			nviResources:    []any{listResource},
			searchParams:    "subject:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value),
			expectedStatus:  http.StatusOK,
			expectedEntries: 1,
			expectedSearch:  "List?subject%3Aidentifier=http%3A%2F%2Fminvws.github.io%2Fgeneriekefuncties-docs%2FNamingSystem%2Fnvi-identifier%7Cabcdefghi",
		},
		{
			name:            "searches with source.identifier",
			nviResources:    []any{listResource},
			searchParams:    "source:identifier=http%3A%2F%2Fexample.org%2Fdevice-identifiers%7CEHR-SYS-2024-001",
			expectedStatus:  http.StatusOK,
			expectedEntries: 1,
			expectedSearch:  "List?source%3Aidentifier=http%3A%2F%2Fexample.org%2Fdevice-identifiers%7CEHR-SYS-2024-001",
		},
		{
			name:           "NVI returns next page",
			nviResources:   []any{listResource, listResource},
			searchParams:   "patient:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value) + "&_count=1",
			expectedStatus: http.StatusUnprocessableEntity,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTooCostly,
						Diagnostics: to.Ptr("NVI returned more results than can be handled. Please refine your search, or increase _count."),
					},
				},
			},
		},
		{
			name:              "NVI is down",
			nviTransportError: assert.AnError,
			expectedStatus:    http.StatusServiceUnavailable,
			expectedOperationOutcome: &fhir.OperationOutcome{
				Issue: []fhir.OperationOutcomeIssue{
					{
						Severity:    fhir.IssueSeverityError,
						Code:        fhir.IssueTypeTransient,
						Diagnostics: to.Ptr("Failed to search for List resources at NVI"),
					},
				},
			},
		},
	}
}

func assertSearchListsResult(t *testing.T, nvi *test.StubFHIRClient, testCase searchListsTestCase, httpResponse *httptest.ResponseRecorder) {
	require.Equal(t, testCase.expectedStatus, httpResponse.Code)
	responseData, _ := io.ReadAll(httpResponse.Body)

	if testCase.expectedOperationOutcome != nil {
		var operationOutcome fhir.OperationOutcome
		err := json.Unmarshal(responseData, &operationOutcome)
		require.NoError(t, err)
		require.Equal(t, testCase.expectedOperationOutcome, &operationOutcome)
	} else {
		t.Run("assert BSNs are translated to transport tokens, as search input to NVI", func(t *testing.T) {
			require.Len(t, nvi.Searches, 1)
			expectedSearch := testCase.expectedSearch
			if expectedSearch == "" {
				expectedSearch = "List?subject%3Aidentifier=http%3A%2F%2Fminvws.github.io%2Fgeneriekefuncties-docs%2FNamingSystem%2Fnvi-identifier%7Cabcdefghi"
			}
			assert.Equal(t, expectedSearch, nvi.Searches[0])
		})
	}
	if testCase.expectedEntries > 0 {
		var bundle fhir.Bundle
		err := json.Unmarshal(responseData, &bundle)
		require.NoError(t, err)
		require.Len(t, bundle.Entry, testCase.expectedEntries)
	}
}

func TestComponent_SearchNVILists(t *testing.T) {
	// NVI stores List resources with tokenized (transport token) identifiers.
	listResource := testUtil.ParseJSON[fhir.List](t, testdata.FS, "list-resource-tokenized.json")

	for _, testCase := range searchNVIListsTestCases(listResource) {
		t.Run(testCase.name, func(t *testing.T) {
			const localURA = "1"
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, localURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
			nvi := &test.StubFHIRClient{
				Resources: testCase.nviResources,
				Error:     testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}

			searchParams := testCase.searchParams
			if searchParams == "" {
				searchParams = "patient:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value)
			}
			patient, subject, source, code, count := searchParamFields(t, searchParams)

			result, err := component.SearchNVILists(t.Context(), api.SearchNVIListsRequestObject{
				Params: api.SearchNVIListsParams{
					XTenantID:         mustTenantID(t, coding.URANamingSystem+"|"+localURA),
					PatientIdentifier: patient,
					SubjectIdentifier: subject,
					SourceIdentifier:  source,
					Code:              code,
					UnderscoreCount:   count,
				},
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitSearchNVIListsResponse(httpResponse))

			assertSearchListsResult(t, nvi, testCase, httpResponse)
		})
	}
}

// TestComponent_SearchNVIListsForm covers the same cases as TestComponent_SearchNVILists, via the
// form-encoded POST /nvi/List/_search operation instead of GET /nvi/List's query parameters.
// It does not cover a malformed form body (e.g. an unparseable ";"): the generated strict server
// wrapper parses the form body with r.ParseForm() before SearchNVIListsForm is ever called, so that
// failure is now caught by the framework, not by component logic — there's nothing left at this
// level to unit-test for that case.
func TestComponent_SearchNVIListsForm(t *testing.T) {
	listResource := testUtil.ParseJSON[fhir.List](t, testdata.FS, "list-resource-tokenized.json")

	for _, testCase := range searchNVIListsTestCases(listResource) {
		t.Run(testCase.name, func(t *testing.T) {
			const localURA = "1"
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
			pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, localURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
			nvi := &test.StubFHIRClient{
				Resources: testCase.nviResources,
				Error:     testCase.nviTransportError,
			}
			component := Component{
				fhirClientFn: func(_ context.Context, _ string) (fhirclient.Client, error) {
					return nvi, nil
				},
				pseudonymizer: pseudonymizer,
				audience:      "nvi",
			}

			searchParams := testCase.searchParams
			if searchParams == "" {
				searchParams = "patient:identifier=" + url.PathEscape(*bsnIdentifier.System+"|"+*bsnIdentifier.Value)
			}
			patient, subject, source, code, count := searchParamFields(t, searchParams)
			body := api.SearchNVIListsFormFormdataRequestBody{
				PatientIdentifier: patient,
				SubjectIdentifier: subject,
				SourceIdentifier:  source,
				Code:              code,
				UnderscoreCount:   count,
			}

			result, err := component.SearchNVIListsForm(t.Context(), api.SearchNVIListsFormRequestObject{
				Params: api.SearchNVIListsFormParams{XTenantID: mustTenantID(t, coding.URANamingSystem+"|"+localURA)},
				Body:   &body,
			})
			require.NoError(t, err)
			httpResponse := httptest.NewRecorder()
			require.NoError(t, result.VisitSearchNVIListsFormResponse(httpResponse))

			assertSearchListsResult(t, nvi, testCase, httpResponse)
		})
	}
}

func TestComponent_identifierToToken(t *testing.T) {
	testCases := []struct {
		name             string
		inputIdentifier  fhir.Identifier
		audience         string
		mockReturnToken  *fhir.Identifier
		mockReturnError  error
		expectedToken    *fhir.Identifier
		expectedError    bool
		expectedErrorMsg string
	}{
		{
			name: "successfully tokenizes BSN identifier",
			inputIdentifier: fhir.Identifier{
				System: to.Ptr(coding.BSNNamingSystem),
				Value:  to.Ptr("123456789"),
			},
			audience: "nvi",
			mockReturnToken: &fhir.Identifier{
				System: to.Ptr(coding.BSNTransportTokenNamingSystem),
				Value:  to.Ptr("abcdefghi"),
			},
			expectedToken: &fhir.Identifier{
				System: to.Ptr(coding.BSNTransportTokenNamingSystem),
				Value:  to.Ptr("abcdefghi"),
			},
			expectedError: false,
		},
		{
			name: "handles pseudonymizer error",
			inputIdentifier: fhir.Identifier{
				System: to.Ptr(coding.BSNNamingSystem),
				Value:  to.Ptr("invalid"),
			},
			audience:         "nvi",
			mockReturnError:  assert.AnError,
			expectedError:    true,
			expectedErrorMsg: "Failed to pseudonymize BSN identifier",
		},
		{
			name: "handles different audience",
			inputIdentifier: fhir.Identifier{
				System: to.Ptr(coding.BSNNamingSystem),
				Value:  to.Ptr("987654321"),
			},
			audience: "different-audience",
			mockReturnToken: &fhir.Identifier{
				System: to.Ptr(coding.BSNTransportTokenNamingSystem),
				Value:  to.Ptr("xyz123"),
			},
			expectedToken: &fhir.Identifier{
				System: to.Ptr(coding.BSNTransportTokenNamingSystem),
				Value:  to.Ptr("xyz123"),
			},
			expectedError: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)

			pseudonymizer.EXPECT().
				IdentifierToToken(gomock.Any(), tc.inputIdentifier, "1", tc.audience, "nationale-verwijsindex").
				Return(tc.mockReturnToken, tc.mockReturnError).
				Times(1)

			component := Component{
				pseudonymizer: pseudonymizer,
			}

			result, err := component.identifierToToken(t.Context(), tc.inputIdentifier, "1", tc.audience)

			if tc.expectedError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedErrorMsg)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.expectedToken, result)
			}
		})
	}
}

func TestComponent_tokenizeFHIRSearchToken(t *testing.T) {
	const localURA = "1"
	ctrl := gomock.NewController(t)
	pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
	pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, localURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
	component := Component{pseudonymizer: pseudonymizer}

	t.Run("BSN token is tokenized", func(t *testing.T) {
		result, err := component.tokenizeFHIRSearchToken(t.Context(), *bsnIdentifier.System+"|"+*bsnIdentifier.Value, localURA, "nvi")
		require.NoError(t, err)
		assert.Equal(t, *bsnTokenIdentifier.System+"|"+*bsnTokenIdentifier.Value, result)
	})
	t.Run("non-BSN token is returned unchanged", func(t *testing.T) {
		const searchToken = "http://example.org/device-identifiers|EHR-SYS-2024-001"
		result, err := component.tokenizeFHIRSearchToken(t.Context(), searchToken, localURA, "nvi")
		require.NoError(t, err)
		assert.Equal(t, searchToken, result)
	})
	t.Run("BSN token without a value is rejected", func(t *testing.T) {
		searchToken := *bsnIdentifier.System + "|"
		_, err := component.tokenizeFHIRSearchToken(t.Context(), searchToken, localURA, "nvi")
		require.Error(t, err)
		assert.NotContains(t, err.Error(), searchToken)
		assert.Equal(t, http.StatusBadRequest, fhirapi.StatusCodeForError(err))
	})
}

// TestComponent_NoPatientDataInLogsOrResponses searches by BSN against an NVI that fails, and
// checks that neither the BSN nor its transport token ends up in the (debug) log output or in
// the response.
func TestComponent_NoPatientDataInLogsOrResponses(t *testing.T) {
	const localURA = "1"
	bsn := *bsnIdentifier.Value
	token := *bsnTokenIdentifier.Value

	search := func(t *testing.T, nviURL string) (logOutput string, responseBody string) {
		t.Helper()
		var logs bytes.Buffer
		originalLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		t.Cleanup(func() { slog.SetDefault(originalLogger) })

		ctrl := gomock.NewController(t)
		pseudonymizer := pseudonymisation.NewMockPseudonymizer(ctrl)
		pseudonymizer.EXPECT().IdentifierToToken(gomock.Any(), bsnIdentifier, localURA, "nvi", "nationale-verwijsindex").Return(&bsnTokenIdentifier, nil).AnyTimes()
		component, err := New(Config{FHIRBaseURL: nviURL, Audience: "nvi"}, func(_ context.Context, _ []string, _ string, _ string) (*http.Client, error) {
			return &http.Client{}, nil
		}, pseudonymizer)
		require.NoError(t, err)

		result, err := component.SearchNVILists(t.Context(), api.SearchNVIListsRequestObject{
			Params: api.SearchNVIListsParams{
				XTenantID:         mustTenantID(t, coding.URANamingSystem+"|"+localURA),
				PatientIdentifier: to.Ptr(*bsnIdentifier.System + "|" + bsn),
			},
		})
		require.NoError(t, err)
		httpResponse := httptest.NewRecorder()
		require.NoError(t, result.VisitSearchNVIListsResponse(httpResponse))
		assert.GreaterOrEqual(t, httpResponse.Code, 400)
		return logs.String(), httpResponse.Body.String()
	}
	assertNoPatientData := func(t *testing.T, logOutput string, responseBody string) {
		t.Helper()
		require.NotEmpty(t, logOutput)
		for _, value := range []string{bsn, token} {
			assert.NotContains(t, logOutput, value)
			assert.NotContains(t, responseBody, value)
		}
	}

	t.Run("NVI answers with an OperationOutcome that echoes the search", func(t *testing.T) {
		nviServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/fhir+json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(fhir.OperationOutcome{Issue: []fhir.OperationOutcomeIssue{{
				Severity:    fhir.IssueSeverityError,
				Code:        fhir.IssueTypeInvalid,
				Diagnostics: to.Ptr("Invalid search: " + r.URL.RawQuery + " (" + r.URL.Query().Get("subject:identifier") + ")"),
			}}})
		}))
		t.Cleanup(nviServer.Close)

		logOutput, responseBody := search(t, nviServer.URL)

		assertNoPatientData(t, logOutput, responseBody)
		assert.Contains(t, logOutput, "Invalid search: subject%3Aidentifier=[redacted] ([redacted])", "the NVI's diagnostics are kept for the operator")
	})
	t.Run("NVI is unreachable", func(t *testing.T) {
		nviServer := httptest.NewServer(http.NotFoundHandler())
		nviServer.Close()

		logOutput, responseBody := search(t, nviServer.URL)

		assertNoPatientData(t, logOutput, responseBody)
	})
}
