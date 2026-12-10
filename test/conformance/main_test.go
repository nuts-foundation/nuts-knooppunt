package conformance

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	fhirclient "github.com/SanteonNL/go-fhir-client"
	koanfyaml "github.com/knadh/koanf/parsers/yaml"
	"github.com/nuts-foundation/nuts-knooppunt/test/e2e/harness"
	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/hapi"
)

// envHAPI makes the suite start a HAPI FHIR server itself and run against it, as CI does:
//
//	helm              the settings the Helm chart ships (helm/nuts-knooppunt/values.yaml, fhir.configExtra)
//	helm-partitioned  the same, with partitioning on and each role in its own partition (as docker compose
//	                  and the test environments run it)
//	defaults          HAPI's own defaults: a negative control, which must fail QD-02 and QD-07
//	helm-without-placeholders
//	                  the Helm settings without auto_create_placeholder_reference_targets: a negative
//	                  control, which must fail QD-03
//
// The image is envHAPIImage, by default the version the IG names as tested.
const (
	envHAPI      = "KNPT_CONFORMANCE_HAPI"
	envHAPIImage = "KNPT_CONFORMANCE_HAPI_IMAGE"
	// testedHAPIImage is the HAPI FHIR version the IG names as tested (ig/input/pagecontent/hapi.md).
	testedHAPIImage = "hapiproject/hapi:v8.2.0-2"
)

// helmValuesFile holds the HAPI settings the Helm chart ships, relative to this package.
var helmValuesFile = filepath.Join("..", "..", "helm", "nuts-knooppunt", "values.yaml")

func TestMain(m *testing.M) {
	mode := os.Getenv(envHAPI)
	if mode == "" {
		os.Exit(m.Run())
	}
	stop, err := startHAPI(mode)
	if err != nil {
		log.Fatalf("conformance: starting HAPI (%s=%s): %v", envHAPI, mode, err)
	}
	code := m.Run()
	stop()
	os.Exit(code)
}

// startHAPI starts HAPI in the given mode and points the suite at it.
func startHAPI(mode string) (stop func(), err error) {
	var env map[string]string
	partitioned := false
	switch mode {
	case "helm":
		env, err = helmHAPIConfig()
	case "helm-partitioned":
		env, err = helmHAPIConfig()
		// What the Helm chart adds with fhir.multitenancy.enabled (helm/fhir/templates/deployment.yaml).
		// Any hapi.fhir.partitioning.* key turns partitioning on.
		if env != nil {
			env["hapi.fhir.partitioning.allow_references_across_partitions"] = "false"
		}
		partitioned = true
	case "helm-without-placeholders":
		env, err = helmHAPIConfig()
		delete(env, "hapi.fhir.auto_create_placeholder_reference_targets")
	case "defaults":
		env = map[string]string{}
	default:
		return nil, fmt.Errorf("unknown mode %q (want helm, helm-partitioned, helm-without-placeholders or defaults)", mode)
	}
	if err != nil {
		return nil, err
	}
	image := os.Getenv(envHAPIImage)
	if image == "" {
		image = testedHAPIImage
	}
	waitPath := "/fhir/metadata"
	if partitioned {
		waitPath = "/fhir/DEFAULT/metadata"
	}
	log.Printf("conformance: starting %s (%s) with %v", image, mode, env)
	ctx := context.Background()
	container, baseURL, err := harness.StartHAPIContainer(ctx, harness.HAPIOptions{Image: image, Env: env, WaitPath: waitPath})
	stop = func() {
		if container != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = container.Terminate(ctx)
		}
	}
	if err != nil {
		stop()
		return nil, err
	}

	urls := map[string]*url.URL{envQueryURL: baseURL, envAdminURL: baseURL, envPIPURL: baseURL}
	if partitioned {
		tenants := map[string]hapi.Tenant{
			envQueryURL: {Name: "knpt-conformance-query", ID: 1},
			envAdminURL: {Name: "knpt-conformance-admin", ID: 2},
			envPIPURL:   {Name: "knpt-conformance-pip", ID: 3},
		}
		defaultPartition := fhirclient.New(baseURL.JoinPath("DEFAULT"), http.DefaultClient, nil)
		for env, tenant := range tenants {
			if err := hapi.CreateTenant(ctx, tenant, defaultPartition); err != nil {
				stop()
				return nil, fmt.Errorf("create partition %s: %w", tenant.Name, err)
			}
			urls[env] = tenant.BaseURL(baseURL)
		}
	}
	for env, u := range urls {
		_ = os.Setenv(env, u.String())
	}
	_ = os.Setenv(envWrite, "true")
	// CI checks the HAPI settings for every requirement, including those of the optional mCSD sync.
	_ = os.Setenv(envMCSDSync, "true")
	return stop, nil
}

// helmHAPIConfig returns the HAPI settings of the Helm chart: fhir.configExtra in
// helm/nuts-knooppunt/values.yaml, which the chart puts in the HAPI container's environment.
func helmHAPIConfig() (map[string]string, error) {
	data, err := os.ReadFile(helmValuesFile)
	if err != nil {
		return nil, err
	}
	values, err := koanfyaml.Parser().Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", helmValuesFile, err)
	}
	fhirValues, _ := values["fhir"].(map[string]any)
	configExtra, _ := fhirValues["configExtra"].(map[string]any)
	if len(configExtra) == 0 {
		return nil, fmt.Errorf("%s has no fhir.configExtra", helmValuesFile)
	}
	env := make(map[string]string, len(configExtra))
	for key, value := range configExtra {
		env[key] = fmt.Sprint(value)
	}
	return env, nil
}
