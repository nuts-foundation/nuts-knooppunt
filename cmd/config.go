package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"
	"github.com/nuts-foundation/nuts-knooppunt/cmd/core"
	"github.com/nuts-foundation/nuts-knooppunt/component/authn"
	"github.com/nuts-foundation/nuts-knooppunt/component/http"
	"github.com/nuts-foundation/nuts-knooppunt/component/lrza"
	"github.com/nuts-foundation/nuts-knooppunt/component/mcsdadmin"
	"github.com/nuts-foundation/nuts-knooppunt/component/mitz"
	"github.com/nuts-foundation/nuts-knooppunt/component/nutsnode"
	"github.com/nuts-foundation/nuts-knooppunt/component/nvi"
	"github.com/nuts-foundation/nuts-knooppunt/component/pdp"
	"github.com/nuts-foundation/nuts-knooppunt/component/pseudonymisation"
	"github.com/nuts-foundation/nuts-knooppunt/component/tracing"
)

type Config struct {
	core.Config      `koanf:",squash"`
	LRZA             lrza.Config             `koanf:"lrza"`
	MCSDAdmin        mcsdadmin.Config        `koanf:"mcsdadmin"`
	Nuts             nutsnode.Config         `koanf:"nuts"`
	NVI              nvi.Config              `koanf:"nvi"`
	PDP              pdp.Config              `koanf:"pdp"`
	MITZ             mitz.Config             `koanf:"mitz"`
	HTTP             http.Config             `koanf:"http"`
	AuthN            authn.Config            `koanf:"authn"`
	Tracing          tracing.Config          `koanf:"tracing"`
	Pseudonymisation pseudonymisation.Config `koanf:"pseudo"`

	// mcsdConfigured is true when the configuration still has settings (mcsd.*) for the removed
	// mCSD update client. Start warns about them.
	mcsdConfigured bool
}

func DefaultConfig() Config {
	return Config{
		Config: core.DefaultConfig(),
		LRZA:   lrza.DefaultConfig(),
		Nuts: nutsnode.Config{
			Enabled: false,
		},
		MCSDAdmin: mcsdadmin.Config{},
		NVI:       nvi.DefaultConfig(),
		PDP:       pdp.DefaultConfig(),
		MITZ:      mitz.Config{},
		HTTP:      http.DefaultConfig(),
		Tracing:   tracing.DefaultConfig(),
	}
}

// LoadConfig loads configuration from YAML file and environment variables
func LoadConfig() (Config, error) {
	// Initialize koanf instance
	k := koanf.New(".")

	// Load default configuration first
	defaultConfig := DefaultConfig()
	if err := k.Load(structs.Provider(defaultConfig, "koanf"), nil); err != nil {
		return Config{}, err
	}

	// Try config files in config directory only
	configFiles := []string{"config/knooppunt.yml"}

	for _, cf := range configFiles {
		if _, err := os.Stat(cf); err == nil {
			if err := k.Load(file.Provider(cf), yaml.Parser()); err != nil {
				return Config{}, fmt.Errorf("failed to load config file %s: %w", cf, err)
			}
			break
		}
	}

	// Load environment variables with KNPT_ prefix
	if err := k.Load(env.Provider("KNPT_", ".", func(s string) string {
		// Convert KNPT_LRZA_QUERYBASEURL to lrza.querybaseurl
		// First remove the prefix and convert to lowercase
		key := strings.TrimPrefix(s, "KNPT_")
		parts := strings.Split(key, "_")

		// Convert to lowercase path
		result := make([]string, len(parts))
		for i, part := range parts {
			result[i] = strings.ToLower(part)
		}
		return strings.Join(result, ".")
	}), nil); err != nil {
		return Config{}, err
	}

	// Unmarshal into config struct
	var config Config
	if err := k.Unmarshal("", &config); err != nil {
		return Config{}, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// koanf ignores unknown keys, so the settings of the removed mCSD update client would be
	// dropped silently.
	config.mcsdConfigured = k.Exists("mcsd")

	return config, nil
}
