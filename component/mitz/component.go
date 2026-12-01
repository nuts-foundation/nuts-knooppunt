package mitz

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/api"
	"github.com/nuts-foundation/nuts-knooppunt/api/mitzpublic"
	"github.com/nuts-foundation/nuts-knooppunt/component"
	"github.com/nuts-foundation/nuts-knooppunt/component/mitz/xacml"
	"github.com/nuts-foundation/nuts-knooppunt/component/tracing"
	"github.com/nuts-foundation/nuts-knooppunt/lib/fhirapi"
	"github.com/nuts-foundation/nuts-knooppunt/lib/fhirutil"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"github.com/nuts-foundation/nuts-knooppunt/lib/tlsutil"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/caramel/to"
	"github.com/zorgbijjou/golang-fhir-models/fhir-models/fhir"
)

// Config holds the configuration for the MITZ component
type Config struct {
	// Enabled turns on the Mitz component. Defaults to false.
	Enabled        bool `koanf:"enabled"`
	tlsutil.Config `koanf:",squash"`
	MitzBase       string `koanf:"mitzbase"`
	GatewaySystem  string `koanf:"gatewaysystem"`
	SourceSystem   string `koanf:"sourcesystem"`
	// NotifyEndpoint is the URL for subscription notifications
	NotifyEndpoint string `koanf:"notifyendpoint"`
	// NotifyForwardURL is where a received notification is relayed to, unchanged.
	// Empty leaves /mitz/notify acknowledging and discarding.
	NotifyForwardURL string `koanf:"notifyforwardurl"`
}

var _ component.Lifecycle = (*Component)(nil)

// Component is the MITZ component that handles FHIR consent bundles
type Component struct {
	client               fhirclient.Client
	httpClient           *http.Client
	consentCheckEndpoint string
	gatewaySystem        string
	sourceSystem         string
	notifyEndpoint       string
	notifyForwardURL     string
	forwardClient        *http.Client
}

const (
	subscriptionPath    = "/abonnementen/fhir"
	consentCheckPath    = "/geslotenautorisatievraag/xacml3"
	fhirJSONContentType = "application/fhir+json"
)

// New creates a new MITZ component
func New(config Config) (*Component, error) {
	if config.MitzBase == "" {
		return nil, fmt.Errorf("mitz.mitzbase must be configured when MITZ component is enabled (or set mitz.enabled to false)")
	}

	// Parse base URL and construct subscription endpoint
	baseURL, err := url.Parse(config.MitzBase)
	if err != nil {
		return nil, fmt.Errorf("invalid mitzbase URL: %w", err)
	}
	subscriptionURL := baseURL.JoinPath(subscriptionPath)

	// Create HTTP client with optional mTLS configuration
	httpClient, err := createHTTPClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP client: %w", err)
	}

	consentCheckEndpoint := baseURL.JoinPath(consentCheckPath).String()

	if config.NotifyForwardURL != "" {
		forwardURL, err := url.Parse(config.NotifyForwardURL)
		if err != nil || (forwardURL.Scheme != "http" && forwardURL.Scheme != "https") || forwardURL.Host == "" {
			return nil, fmt.Errorf("notifyforwardurl must be an absolute http(s) URL, got %q", config.NotifyForwardURL)
		}
	}

	return &Component{
		client:               fhirclient.New(subscriptionURL, httpClient, fhirutil.ClientConfig()),
		httpClient:           httpClient,
		consentCheckEndpoint: consentCheckEndpoint,
		gatewaySystem:        config.GatewaySystem,
		sourceSystem:         config.SourceSystem,
		notifyEndpoint:       config.NotifyEndpoint,
		notifyForwardURL:     config.NotifyForwardURL,
		forwardClient: &http.Client{
			Transport:     tracing.WrapTransport(nil),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// createHTTPClient creates an HTTP client with optional mTLS configuration and OpenTelemetry instrumentation
func createHTTPClient(config Config) (*http.Client, error) {
	var transport http.RoundTripper = http.DefaultTransport

	// If TLS certificate is configured, set up mTLS
	if config.TLSCertFile != "" {
		tlsConfig, err := tlsutil.CreateTLSConfig(config.Config)
		if err != nil {
			// Fail early when TLS is explicitly configured but setup fails
			return nil, fmt.Errorf("TLS is configured but failed to load: %w", err)
		}

		// Create transport with TLS config
		transport = &http.Transport{
			TLSClientConfig: tlsConfig,
		}
		slog.Info("Successfully configured mTLS for MITZ connection", slog.String("certFile", config.TLSCertFile))
	} else {
		slog.Info("No TLS certificate configured, using plain HTTP client for MITZ connection")
	}

	return &http.Client{
		Transport: tracing.WrapTransport(transport),
	}, nil
}

// RegisterHttpHandlers registers the HTTP handlers for the MITZ component. /mitz/Subscription
// isn't registered here: it's served through the generated OpenAPI strict server, wired up in
// strictAPIServer.RegisterHttpHandlers in package cmd. /mitz/notify is generated from a separate
// spec, mitz-public.openapi.yaml (see api/mitzpublic), since it's served on the public interface
// and isn't part of openapi.yaml; Component implements its StrictServerInterface directly, since
// it's the sole operation and the sole owning component.
//
// A custom RequestErrorHandlerFunc replaces the generated default (400 Bad Request): MITZ
// sometimes sends XML bodies despite the fhir+json content type the spec declares, which the
// generated JSON body binding can't decode. Such a notification is acknowledged like any other,
// and forwarded like any other when a forward URL is configured: the relay works from the bytes
// captureNotifyBody kept, not from the decoded body. captureNotifyBody also bounds every
// notification to 1 MiB, whether or not it is forwarded.
func (c *Component) RegisterHttpHandlers(publicMux *http.ServeMux, internalMux *http.ServeMux) {
	handler := mitzpublic.NewStrictHandlerWithOptions(c, nil, mitzpublic.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.DebugContext(r.Context(), "MITZ notification body could not be decoded", logging.Error(err))
			w.WriteHeader(c.acknowledge(r.Context()))
		},
	})
	// Outside the strict handler: it has to see the body before the generated
	// JSON binding consumes it.
	options := mitzpublic.StdHTTPServerOptions{BaseRouter: publicMux, Middlewares: []mitzpublic.MiddlewareFunc{captureNotifyBody}}
	mitzpublic.HandlerWithOptions(handler, options)
}

// Start starts the component
func (c *Component) Start() error {
	return nil
}

// Stop stops the component
func (c *Component) Stop(ctx context.Context) error {
	return nil
}

var _ mitzpublic.StrictServerInterface = (*Component)(nil)

// acknowledge forwards the notification when that is configured, and returns
// the status Mitz is answered with: 204, or 502 when delivery to the source
// system was not confirmed.
func (c *Component) acknowledge(ctx context.Context) int {
	if c.notifyForwardURL == "" {
		return http.StatusNoContent
	}
	if err := c.forwardNotification(ctx); err != nil {
		slog.WarnContext(ctx, "MITZ notification was not forwarded", logging.Error(err))
		return http.StatusBadGateway
	}
	return http.StatusNoContent
}

// ReceiveMitzNotification handles FHIR consent bundle notifications. The
// Knooppunt does not interpret them: it acknowledges them, after relaying them
// to the source system when a forward URL is configured (see acknowledge).
func (c *Component) ReceiveMitzNotification(ctx context.Context, _ mitzpublic.ReceiveMitzNotificationRequestObject) (mitzpublic.ReceiveMitzNotificationResponseObject, error) {
	slog.DebugContext(ctx, "Received FHIR consent bundle notification")
	if c.acknowledge(ctx) == http.StatusBadGateway {
		return mitzpublic.ReceiveMitzNotification502Response{}, nil
	}
	return mitzpublic.ReceiveMitzNotification204Response{}, nil
}

// CheckConsent triggers a consent check by invoking MITZ closed query.
// This is a non-HTTP function that can be invoked programmatically.
// It takes an AuthzRequest containing all required parameters for the consent check.
// Returns an XACMLResponse containing the decision (Permit/Deny/NotApplicable/Indeterminate) and the full XML response.
func (c *Component) CheckConsent(ctx context.Context, authzReq xacml.AuthzRequest) (*xacml.XACMLResponse, error) {
	if c.consentCheckEndpoint == "" {
		return nil, fmt.Errorf("consent check endpoint not configured")
	}

	authnDecisionQueryXml, err := xacml.CreateAuthzDecisionQuery(authzReq)
	if err != nil {
		return nil, fmt.Errorf("failed to create authorization decision query: %w", err)
	}

	// Log the XML request with every BSN-scoped InstanceIdentifier redacted.
	slog.DebugContext(ctx, "Sending consent check request to MITZ",
		slog.String("endpoint", c.consentCheckEndpoint),
		slog.String("xmlPayload", xacml.RedactBSN(authnDecisionQueryXml)))

	// Create HTTP request with XML payload
	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.consentCheckEndpoint,
		bytes.NewBufferString(authnDecisionQueryXml),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}

	// Set XML content type
	httpReq.Header.Set("Content-Type", "text/xml")

	// Send request using mTLS-configured HTTP client
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to send consent check request to MITZ", logging.Error(err))
		return nil, fmt.Errorf("failed to send consent check request: %w", err)
	}
	defer resp.Body.Close()

	// Read response body
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to read consent check response", logging.Error(err))
		return nil, fmt.Errorf("failed to read consent check response: %w", err)
	}

	// The response body is neither logged nor put in an error: MITZ echoes the resource-id (BSN)
	// back because IncludeInResult="true" is set on the request, and may include BSNs we never
	// sent (e.g. of a legal representative) in places xacml.RedactBSN doesn't cover.
	slog.DebugContext(ctx, "Received consent check response from MITZ", slog.Int("statusCode", resp.StatusCode))

	// Check for non-2xx status
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("consent check failed with status %d", resp.StatusCode)
	}

	// Parse the XACML response to extract the decision
	xacmlResp, err := xacml.ParseXACMLResponse(responseBody)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to parse XACML response", logging.Error(err))
		return nil, fmt.Errorf("failed to parse XACML response: %w", err)
	}

	slog.DebugContext(ctx, "Consent check decision", slog.String("decision", xacmlResp.Decision.String()))

	return xacmlResp, nil
}

// validateMITZSubscription validates that a Subscription resource meets MITZ requirements
func validateMITZSubscription(subscription fhir.Subscription) *fhirapi.Error {
	// Validate status
	if subscription.Status != fhir.SubscriptionStatusRequested {
		return &fhirapi.Error{
			Message:   fmt.Sprintf("Subscription.status must be 'requested', got '%s'", subscription.Status),
			IssueType: fhir.IssueTypeValue,
		}
	}

	// Validate reason
	if subscription.Reason != "OTV" {
		return &fhirapi.Error{
			Message:   fmt.Sprintf("Subscription.reason must be 'OTV', got '%s'", subscription.Reason),
			IssueType: fhir.IssueTypeValue,
		}
	}

	// Validate criteria format and extract query parameters
	if !strings.HasPrefix(subscription.Criteria, "Consent?") {
		return &fhirapi.Error{
			Message:   "Subscription.criteria must start with 'Consent?'",
			IssueType: fhir.IssueTypeValue,
		}
	}

	// Extract and parse query string
	queryStr := strings.TrimPrefix(subscription.Criteria, "Consent?")
	queryParams, err := url.ParseQuery(queryStr)
	if err != nil {
		return &fhirapi.Error{
			Message:   fmt.Sprintf("Invalid criteria query string: %v", err),
			IssueType: fhir.IssueTypeValue,
		}
	}

	// Validate _query parameter
	if queryParams.Get("_query") != "otv" {
		return &fhirapi.Error{
			Message:   "Subscription.criteria must contain '_query=otv' parameter",
			IssueType: fhir.IssueTypeValue,
		}
	}

	// Validate required parameters are present
	requiredParams := []string{"patientid", "providerid", "providertype"}
	for _, param := range requiredParams {
		if queryParams.Get(param) == "" {
			return &fhirapi.Error{
				Message:   fmt.Sprintf("Subscription.criteria must contain '%s' parameter", param),
				IssueType: fhir.IssueTypeValue,
			}
		}
	}

	// Validate channel
	if subscription.Channel.Type != fhir.SubscriptionChannelTypeRestHook {
		return &fhirapi.Error{
			Message:   fmt.Sprintf("Subscription.channel.type must be 'rest-hook', got '%s'", subscription.Channel.Type),
			IssueType: fhir.IssueTypeValue,
		}
	}

	for _, ext := range subscription.Extension {
		// Only allow these extensions
		if ext.Url != "http://fhir.nl/StructureDefinition/Patient.birthDate" &&
			ext.Url != "http://fhir.nl/StructureDefinition/GatewaySystem" &&
			ext.Url != "http://fhir.nl/StructureDefinition/SourceSystem" {
			return &fhirapi.Error{
				Message:   fmt.Sprintf("Unsupported extension URL: %s", ext.Url),
				IssueType: fhir.IssueTypeNotSupported,
			}
		}
	}

	return nil
}

// addConfigExtensions adds GatewaySystem and SourceSystem extensions from config to the subscription
func (c *Component) addConfigExtensions(ctx context.Context, subscription *fhir.Subscription) {
	// Gateway system extension
	if c.gatewaySystem != "" {
		slog.DebugContext(ctx, "Adding GatewaySystem from configuration", slog.String("oid", c.gatewaySystem))
		subscription.Extension = append(subscription.Extension, fhir.Extension{
			Url:      "http://fhir.nl/StructureDefinition/GatewaySystem",
			ValueOid: to.Ptr(c.gatewaySystem),
		})
	}

	// Source system extension
	if c.sourceSystem != "" {
		slog.DebugContext(ctx, "Adding SourceSystem from configuration", slog.String("oid", c.sourceSystem))
		subscription.Extension = append(subscription.Extension, fhir.Extension{
			Url:      "http://fhir.nl/StructureDefinition/SourceSystem",
			ValueOid: to.Ptr(c.sourceSystem),
		})
	}
}

// CreateSubscription validates a MITZ consent Subscription, fills in gateway/source system
// extensions and a default channel endpoint/payload from configuration, and creates it at MITZ.
func (c *Component) CreateSubscription(ctx context.Context, resource fhir.Subscription) (*fhir.Subscription, error) {
	// Validate the subscription resource
	if err := validateMITZSubscription(resource); err != nil {
		return nil, err
	}

	// Add gateway and source system extensions from config
	c.addConfigExtensions(ctx, &resource)

	// Set default payload if not provided
	if resource.Channel.Payload == nil || *resource.Channel.Payload == "" {
		resource.Channel.Payload = to.Ptr(fhirJSONContentType)
		slog.DebugContext(ctx, "Set default channel payload", slog.String("payload", fhirJSONContentType))
	}

	// Use endpoint from configuration if not already provided in the request
	if resource.Channel.Endpoint == nil || *resource.Channel.Endpoint == "" {
		if c.notifyEndpoint != "" {
			resource.Channel.Endpoint = to.Ptr(c.notifyEndpoint)
			slog.DebugContext(ctx, "Set subscription channel endpoint from configuration", slog.String("endpoint", c.notifyEndpoint))
		} else {
			slog.WarnContext(ctx, "No subscription notify endpoint configured")
		}
	} else {
		slog.DebugContext(ctx, "Using channel endpoint from incoming subscription", slog.String("endpoint", *resource.Channel.Endpoint))
	}

	// Send subscription to configured FHIR endpoint
	// The MITZ endpoint should respond with 202 Accepted
	// Note: The go-fhir-client library only supports JSON, not XML
	// XML support would require manually constructing the HTTP request
	var headers fhirclient.Headers
	err := c.client.CreateWithContext(ctx, resource, nil, fhirclient.ResponseHeaders(&headers))
	if err != nil {
		// Check if it's an OperationOutcome error to extract status code
		if outcomeErr, ok := err.(fhirclient.OperationOutcomeError); ok {
			switch outcomeErr.HttpStatusCode {
			case http.StatusBadRequest:
				err = &fhirapi.Error{
					Message:   "FHIR resource does not meet specifications",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeInvalid,
				}
			case http.StatusUnauthorized:
				err = &fhirapi.Error{
					Message:   "Not authorized to create subscription at MITZ endpoint",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeSecurity,
				}
			case http.StatusNotFound:
				err = &fhirapi.Error{
					Message:   "MITZ endpoint not found",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeNotFound,
				}
			case http.StatusUnprocessableEntity:
				err = &fhirapi.Error{
					Message:   "MITZ business rules are not met",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeBusinessRule,
				}
			case http.StatusTooManyRequests:
				err = &fhirapi.Error{
					Message:   "Too many requests to MITZ endpoint",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeThrottled,
				}
			default:
				err = &fhirapi.Error{
					Message:   "Failed to create subscription at MITZ endpoint",
					Cause:     fhirutil.RedactClientError(err),
					IssueType: fhir.IssueTypeTransient,
				}
			}
			return nil, err
		}
		// NOTE: preserves a pre-existing quirk — if err isn't a fhirclient.OperationOutcomeError,
		// execution falls through here and the subscription is reported as created despite the
		// failure, exactly as handleSubscribe did before this method was split out.
	}

	location := headers.Header.Get("Location")
	// Extract ID from Location header (e.g., "Subscription/8904A5ED-713A-4A63-9B24-954AC7B7052D" -> "8904A5ED-713A-4A63-9B24-954AC7B7052D")
	if location != "" {
		parts := strings.Split(location, "/")
		if len(parts) > 1 {
			resource.Id = to.Ptr(parts[len(parts)-1])
		}
	}

	return &resource, nil
}

func (c *Component) CreateMitzSubscription(ctx context.Context, request api.CreateMitzSubscriptionRequestObject) (api.CreateMitzSubscriptionResponseObject, error) {
	result, err := c.CreateSubscription(ctx, *request.Body)
	if err != nil {
		return api.NewOperationOutcomeResponse(ctx, err), nil
	}
	return api.CreateMitzSubscription201ApplicationFhirPlusJSONResponse(*result), nil
}
