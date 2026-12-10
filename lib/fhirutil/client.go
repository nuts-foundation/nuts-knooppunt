package fhirutil

import (
	"log/slog"
	"net/http"

	"github.com/SanteonNL/go-fhir-client"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
)

// The constructors below hold the client configuration per FHIR server role, so the conformance suite
// (test/conformance) calls each server the way the Knooppunt does. They don't set MaxResponseSize, so
// fhirclient.New applies its default limit (10 MiB). See the FHIR server requirements IG (ig/) for what
// each role's server must support.

// QueryDirectoryClientConfig is the configuration of the clients that write the local mCSD Query
// Directory (component/mcsd and component/lrza): searches by GET.
func QueryDirectoryClientConfig() *fhirclient.Config {
	return &fhirclient.Config{UsePostSearch: false}
}

// AdministrationDirectoryClientConfig is the configuration of the clients that read a (remote) mCSD
// Administration Directory or the Root Directory during synchronization (component/mcsd), and the LRZA
// (component/lrza): searches by GET.
func AdministrationDirectoryClientConfig() *fhirclient.Config {
	return &fhirclient.Config{UsePostSearch: false}
}

// PIPClientConfig is the configuration of the client that calls the Policy Information Point
// (component/pdp): searches by GET.
func PIPClientConfig() *fhirclient.Config {
	return &fhirclient.Config{UsePostSearch: false}
}

// ClientConfig is the configuration of the clients that manage the own mCSD Administration Directory
// (component/mcsdadmin) and call Mitz: searches by POST [type]/_search, and every request carries
// Cache-Control: no-cache. The NVI client starts from it and searches by GET instead.
func ClientConfig() *fhirclient.Config {
	config := fhirclient.DefaultConfig()
	config.DefaultOptions = []fhirclient.Option{
		fhirclient.RequestHeaders(map[string][]string{
			"Cache-Control": {"no-cache"},
		}),
	}
	// Neither the response body nor the request's query values are logged: both may carry patient
	// data (search values, resource contents). An OperationOutcome in the body reaches the log
	// through the client's error instead, redacted by RedactClientError.
	config.Non2xxStatusHandler = func(response *http.Response, _ []byte) {
		slog.DebugContext(response.Request.Context(), "Non-2xx status code from FHIR server",
			slog.String("method", response.Request.Method),
			slog.String("url", logging.RedactURL(response.Request.URL)),
			slog.Int("status", response.StatusCode))
	}
	return &config
}
