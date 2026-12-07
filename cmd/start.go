package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/nuts-foundation/nuts-knooppunt/component"
	"github.com/nuts-foundation/nuts-knooppunt/component/authn"
	libHTTPComponent "github.com/nuts-foundation/nuts-knooppunt/component/http"
	"github.com/nuts-foundation/nuts-knooppunt/component/lrza"
	"github.com/nuts-foundation/nuts-knooppunt/component/mcsd"
	"github.com/nuts-foundation/nuts-knooppunt/component/mcsdadmin"
	"github.com/nuts-foundation/nuts-knooppunt/component/mitz"
	"github.com/nuts-foundation/nuts-knooppunt/component/nutsnode"
	"github.com/nuts-foundation/nuts-knooppunt/component/nvi"
	"github.com/nuts-foundation/nuts-knooppunt/component/pdp"
	"github.com/nuts-foundation/nuts-knooppunt/component/pseudonymisation"
	"github.com/nuts-foundation/nuts-knooppunt/component/status"
	"github.com/nuts-foundation/nuts-knooppunt/component/tracing"
	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
	"github.com/pkg/errors"
)

func Start(ctx context.Context, config Config) error {
	if !config.StrictMode {
		slog.WarnContext(ctx, "Strict mode is disabled. This is NOT recommended for production environments!")
	}

	publicMux := http.NewServeMux()
	internalMux := http.NewServeMux()

	// Tracing component must be started first to capture logs and spans from other components.
	// We start it immediately (not in the component loop) so that logs from other component
	// constructors (New functions) are also captured via OTLP.
	config.Tracing.ServiceVersion = status.Version()
	tracingComponent := tracing.New(config.Tracing)
	if err := tracingComponent.Start(); err != nil {
		return errors.Wrap(err, "failed to start tracing component")
	}

	var err error
	var components []component.Lifecycle
	if config.MCSD.Enabled {
		mcsdUpdateClient, err := mcsd.New(config.MCSD)
		if err != nil {
			return errors.Wrap(err, "failed to create mCSD component")
		}
		components = append(components, mcsdUpdateClient)
	} else {
		logDisabled(ctx, "mCSD", "mcsd", config.MCSD.QueryDirectory.FHIRBaseURL != "" || len(config.MCSD.AdministrationDirectories) > 0)
	}

	if config.MCSDAdmin.Enabled {
		mcsdAdminComponent, err := mcsdadmin.New(config.MCSDAdmin)
		if err != nil {
			return errors.Wrap(err, "failed to create mCSD admin component")
		}
		components = append(components, mcsdAdminComponent)
	} else {
		logDisabled(ctx, "mCSD admin", "mcsdadmin", config.MCSDAdmin.FHIRBaseURL != "")
	}

	httpComponent := libHTTPComponent.New(config.HTTP, publicMux, internalMux)
	statusComponent := status.New()
	components = append(components, statusComponent, httpComponent)

	var lrzaClient *lrza.Component
	if config.LRZA.Enabled {
		lrzaClient, err = lrza.New(config.LRZA)
		if err != nil {
			return errors.Wrap(err, "failed to create LRZA component")
		}
		components = append(components, lrzaClient)
	} else {
		logDisabled(ctx, "LRZA", "lrza", config.LRZA.LRZABaseUrl != "")
	}

	if config.Nuts.Enabled {
		// Pass tracing config to nuts-node so it can create its own TracerProvider
		config.Nuts.TracingConfig = nutsnode.TracingConfig{
			OTLPEndpoint: config.Tracing.OTLPEndpoint,
			Insecure:     config.Tracing.Insecure,
		}
		nutsNode, err := nutsnode.New(config.Nuts)
		if err != nil {
			return errors.Wrap(err, "failed to create nuts node component")
		}
		components = append(components, nutsNode)
	} else {
		logDisabled(ctx, "Nuts node", "nuts", false)
	}

	// Create AuthN component
	authnComponent := authn.New(config.AuthN)
	components = append(components, authnComponent)

	// Create MITZ component
	var consentChecker mitz.ConsentChecker
	var mitzComponent *mitz.Component
	if config.MITZ.Enabled {
		mitzComponent, err = mitz.New(config.MITZ)
		if err != nil {
			return errors.Wrap(err, "failed to create MITZ component")
		}
		components = append(components, mitzComponent)
		consentChecker = mitzComponent
	} else {
		logDisabled(ctx, "MITZ", "mitz", config.MITZ.MitzBase != "")
	}

	// Create PDP component
	var pdpComponent *pdp.Component
	if config.PDP.Enabled {
		pdpComponent, err = pdp.New(config.PDP, consentChecker)
		if err != nil {
			return errors.Wrap(err, "failed to create PDP component")
		}
		components = append(components, pdpComponent)
	} else {
		logDisabled(ctx, "PDP", "pdp", config.PDP.PIP.URL != "")
	}

	// Create NVI component
	var nviComponent *nvi.Component
	if config.NVI.Enabled {
		pseudoComponent := pseudonymisation.New(config.Pseudonymisation, authnComponent.MinVWSHTTPClient)

		nviComponent, err = nvi.New(config.NVI, authnComponent.MinVWSHTTPClient, pseudoComponent)
		if err != nil {
			return errors.Wrap(err, "failed to create NVI component")
		}
		components = append(components, nviComponent)
	} else {
		logDisabled(ctx, "NVI", "nvi", config.NVI.FHIRBaseURL != "")
	}

	components = append(components, &strictAPIServer{
		status: statusComponent,
		lrza:   lrzaClient,
		pdp:    pdpComponent,
		nvi:    nviComponent,
		mitz:   mitzComponent,
	})

	// Components: RegisterHandlers()
	for _, cmp := range components {
		cmp.RegisterHttpHandlers(publicMux, internalMux)
	}

	// Components: Start()
	for _, cmp := range components {
		slog.DebugContext(ctx, "Starting component", logging.Component(cmp))
		if err := cmp.Start(); err != nil {
			return errors.Wrapf(err, "failed to start component: %T", cmp)
		}
		slog.DebugContext(ctx, "Component started", logging.Component(cmp))
	}

	// Mark the system ready only after all components have started, so /status
	// doesn't report 200 before dependent state (e.g. PDP's OPA service) is initialized.
	statusComponent.SetReady()

	slog.DebugContext(ctx, "System started, waiting for shutdown...")
	<-ctx.Done()

	// Components: Stop()
	slog.DebugContext(ctx, "Shutdown signalled, stopping components...")
	for _, cmp := range components {
		slog.DebugContext(ctx, "Stopping component", logging.Component(cmp))
		if err := cmp.Stop(ctx); err != nil {
			slog.ErrorContext(ctx, "Error stopping component", logging.Component(cmp), logging.Error(err))
		}
		slog.DebugContext(ctx, "Component stopped", logging.Component(cmp))
	}
	slog.InfoContext(ctx, "Goodbye!")

	// Stop tracing last to ensure all shutdown logs are captured
	if err := tracingComponent.Stop(ctx); err != nil {
		// Can't use slog here as the handler may already be shut down
		fmt.Printf("Error stopping tracing component: %v\n", err)
	}
	return nil
}

// logDisabled logs that a component is disabled. When the component has settings
// anyway, it warns: the operator probably meant to enable it.
func logDisabled(ctx context.Context, name string, configKey string, configured bool) {
	if configured {
		slog.WarnContext(ctx, fmt.Sprintf("%s component is disabled, but it has settings. Set %s.enabled to true to use it.", name, configKey))
		return
	}
	slog.InfoContext(ctx, name+" component is disabled")
}
