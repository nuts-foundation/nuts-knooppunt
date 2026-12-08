package nutsnode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/nuts-foundation/nuts-knooppunt/component/tracing"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// createProxy creates a reverse proxy that forwards requests to the target address.
// It can do the following URL rewriting (in the following order):
// - if removeRoutePrefix is set, it is stripped from the request URL path before forwarding
// - if addRoutePrefix is set, it is prepended to the request URL path before forwarding (this can be useful for /.well-known routes)
//
// A request body over the HTTP component's limit gets 413; any other proxy error gets 502.
func createProxy(targetAddress *url.URL, rewriter ProxyRequestRewriter) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		// Use the tracing transport for automatic client span creation on outgoing requests.
		// This is required for trace context propagation to the proxied service.
		Transport: tracing.WrapTransport(http.DefaultTransport),
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(targetAddress)
			request.Out.Host = request.In.Host
			if rewriter != nil {
				rewriter(request)
			}
			// Propagate trace context (W3C Trace Context headers) to the proxied request.
			// This is needed because the otelhttp transport uses the outgoing request's context,
			// but we need to propagate the trace from the incoming request's context.
			otel.GetTextMapPropagator().Inject(request.In.Context(), propagation.HeaderCarrier(request.Out.Header))
		},
		ErrorHandler: proxyErrorHandler,
	}
}

func proxyErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
		return
	}
	attrs := []any{slog.String("method", r.Method), slog.String("url", logging.RedactURL(r.URL)), logging.Error(err)}
	if errors.Is(err, context.Canceled) {
		// The caller went away mid-request; anyone on the public interface can cause this.
		slog.InfoContext(r.Context(), "Proxy request canceled by client", attrs...)
	} else {
		slog.ErrorContext(r.Context(), "Proxy error", attrs...)
	}
	w.WriteHeader(http.StatusBadGateway)
}

func RemovePrefixRewriter(prefix string) ProxyRequestRewriter {
	return func(request *httputil.ProxyRequest) {
		inPath := request.In.URL.RawPath
		if inPath == "" {
			inPath = request.In.URL.Path
		}
		if prefix == "/" {
			// Special case: root always matches
			request.Out.URL.Path = inPath
			return
		}
		if inPath == prefix || (strings.HasPrefix(inPath, prefix) && (len(inPath) == len(prefix) || inPath[len(prefix)] == '/')) {
			request.Out.URL.Path = strings.TrimPrefix(inPath, prefix)
			if request.Out.URL.Path == "" || !strings.HasPrefix(request.Out.URL.Path, "/") {
				request.Out.URL.Path = "/"
			}
		} else {
			request.Out.URL.Path = inPath
		}
	}
}

type ProxyRequestRewriter func(request *httputil.ProxyRequest)
