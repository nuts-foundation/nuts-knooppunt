package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nuts-foundation/nuts-knooppunt/component"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

var _ component.Lifecycle = (*Component)(nil)
var _ InterfaceInfo = (*Component)(nil)

type InterfaceInfo interface {
	Public() InterfaceConfig
	Internal() InterfaceConfig
}

type Config struct {
	InternalInterface InterfaceConfig `koanf:"internal"`
	PublicInterface   InterfaceConfig `koanf:"public"`
}

type InterfaceConfig struct {
	Address string `koanf:"address"`
	BaseURL string `koanf:"url"`
	// MaxBodySize is the largest request body, in bytes, any route on this interface reads.
	// Routes may apply a tighter limit of their own, but cannot raise it.
	MaxBodySize int64 `koanf:"maxbodysize"`
}

func (c InterfaceConfig) URL() *url.URL {
	u := c.BaseURL
	if u == "" {
		if strings.HasPrefix(c.Address, ":") {
			// E.g. :8080
			hostname, err := os.Hostname()
			if err != nil {
				slog.Warn("Failed to get hostname, defaulting to localhost", logging.Error(err))
				hostname = "localhost"
			}
			u = "http://" + hostname + c.Address
		} else {
			// E.g. localhost:8080
			u = "http://" + c.Address
		}
	}
	result, _ := url.Parse(u)
	return result
}

func DefaultConfig() Config {
	return Config{
		InternalInterface: InterfaceConfig{
			Address:     ":8081",
			MaxBodySize: 10 * mebibyte,
		},
		PublicInterface: InterfaceConfig{
			Address:     ":8080",
			MaxBodySize: 1 * mebibyte,
		},
	}
}

type Component struct {
	publicMux      *http.ServeMux
	publicServer   *http.Server
	internalMux    *http.ServeMux
	internalServer *http.Server
	config         Config
}

// New creates an instance of the HTTP component, which handles the HTTP interfaces for the application.
func New(config Config, publicMux *http.ServeMux, internalMux *http.ServeMux) *Component {
	return &Component{
		config:      config,
		publicMux:   publicMux,
		internalMux: internalMux,
	}
}

func (c *Component) Start() error {
	publicAddr := c.config.PublicInterface.Address
	internalAddr := c.config.InternalInterface.Address
	if c.config.PublicInterface.MaxBodySize <= 0 {
		return fmt.Errorf("http.public.maxbodysize must be greater than 0, got %d", c.config.PublicInterface.MaxBodySize)
	}
	if c.config.InternalInterface.MaxBodySize <= 0 {
		return fmt.Errorf("http.internal.maxbodysize must be greater than 0, got %d", c.config.InternalInterface.MaxBodySize)
	}
	slog.Info("Starting HTTP servers", slog.String("public-address", publicAddr), slog.String("internal-address", internalAddr))

	// Wrap muxes with OpenTelemetry instrumentation for automatic span creation
	// Filter out health check endpoints to avoid polluting traces
	healthCheckFilter := otelhttp.WithFilter(func(r *http.Request) bool {
		return r.URL.Path != "/status" && r.URL.Path != "/health"
	})
	// Format span names to include HTTP method and path for better discernibility
	spanNameFormatter := otelhttp.WithSpanNameFormatter(func(operation string, r *http.Request) string {
		return fmt.Sprintf("%s %s", r.Method, r.URL.Path)
	})
	// The body limit sits inside otelhttp, so the spans record the resulting 413s.
	publicHandler := otelhttp.NewHandler(limitBody(c.publicMux, c.config.PublicInterface.MaxBodySize), "public-api", healthCheckFilter, spanNameFormatter)
	internalHandler := otelhttp.NewHandler(limitBody(c.internalMux, c.config.InternalInterface.MaxBodySize), "internal-api", healthCheckFilter, spanNameFormatter)

	var err error
	c.publicServer, err = createServer(publicAddr, publicHandler, publicWriteTimeout)
	if err != nil {
		return fmt.Errorf("create public HTTP server: %w", err)
	}
	c.internalServer, err = createServer(internalAddr, internalHandler, internalWriteTimeout)
	if err != nil {
		return fmt.Errorf("create internal HTTP server: %w", err)
	}
	return nil
}

func (c *Component) Stop(ctx context.Context) error {
	if c.publicServer != nil {
		if err := c.publicServer.Shutdown(ctx); err != nil {
			return fmt.Errorf("failed to shutdown public HTTP server: %w", err)
		}
	}
	if c.internalServer != nil {
		if err := c.internalServer.Shutdown(ctx); err != nil {
			return fmt.Errorf("failed to shutdown internal HTTP server: %w", err)
		}
	}
	return nil
}

func (c *Component) Public() InterfaceConfig {
	return c.config.PublicInterface
}

func (c *Component) Internal() InterfaceConfig {
	return c.config.InternalInterface
}

func (c *Component) RegisterHttpHandlers(_ *http.ServeMux, _ *http.ServeMux) {
	// Nothing to do here
}

// createServer starts an HTTP server on addr with the timeouts and header limit from limits.go.
// writeTimeout differs per interface, see internalWriteTimeout.
func createServer(addr string, handler http.Handler, writeTimeout time.Duration) (*http.Server, error) {
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	go func() {
		if err := server.Serve(listener); err != nil {
			if !errors.Is(err, http.ErrServerClosed) {
				slog.Error("Failed to start HTTP server", slog.String("address", addr), logging.Error(err))
			}
		}
	}()
	return server, nil
}
