package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig_Default(t *testing.T) {
	config, err := LoadConfig()
	require.NoError(t, err)

	// Should have default values
	assert.False(t, config.Nuts.Enabled)
	assert.Equal(t, "", config.MCSDAdmin.FHIRBaseURL)

	// Only GF Addressing (LRZA) is enabled by default
	assert.True(t, config.LRZA.Enabled)
	assert.False(t, config.NVI.Enabled)
	assert.False(t, config.MITZ.Enabled)
	assert.False(t, config.PDP.Enabled)
	assert.False(t, config.MCSD.Enabled)
	assert.False(t, config.MCSDAdmin.Enabled)

	// MCSD should have default DirectoryResourceTypes
	expectedResourceTypes := []string{"Organization", "Endpoint", "Location", "HealthcareService", "PractitionerRole", "Practitioner"}
	assert.Equal(t, expectedResourceTypes, config.MCSD.DirectoryResourceTypes)

	// HTTP body limits: 1 MiB public, 10 MiB internal
	assert.Equal(t, int64(1<<20), config.HTTP.PublicInterface.MaxBodySize)
	assert.Equal(t, int64(10<<20), config.HTTP.InternalInterface.MaxBodySize)
}

func TestLoadConfig_HTTPMaxBodySizeFromEnvironment(t *testing.T) {
	t.Setenv("KNPT_HTTP_INTERNAL_MAXBODYSIZE", "20971520")
	t.Setenv("KNPT_HTTP_PUBLIC_MAXBODYSIZE", "2097152")

	config, err := LoadConfig()
	require.NoError(t, err)

	assert.Equal(t, int64(20<<20), config.HTTP.InternalInterface.MaxBodySize)
	assert.Equal(t, int64(2<<20), config.HTTP.PublicInterface.MaxBodySize)
}

func TestLoadConfig_FromYAML(t *testing.T) {
	// Create config directory and file
	tempDir := t.TempDir()
	configDir := filepath.Join(tempDir, "config")
	err := os.MkdirAll(configDir, 0755)
	require.NoError(t, err)

	yamlContent := `
mcsd:
  admin:
    "test-org":
      fhirbaseurl: "https://test.example.org/fhir"
  query:
    fhirbaseurl: "http://localhost:9090/fhir"

mcsdadmin:
  fhirbaseurl: "http://localhost:9090/fhir"

nuts:
  enabled: true
`

	configFile := filepath.Join(configDir, "knooppunt.yml")
	err = os.WriteFile(configFile, []byte(yamlContent), 0644)
	require.NoError(t, err)

	// Change to temp directory so config/knooppunt.yml is found
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer os.Chdir(originalDir)

	err = os.Chdir(tempDir)
	require.NoError(t, err)

	config, err := LoadConfig()
	require.NoError(t, err)

	// Check loaded values
	assert.True(t, config.Nuts.Enabled)
	assert.Equal(t, "http://localhost:9090/fhir", config.MCSDAdmin.FHIRBaseURL)
	assert.Equal(t, "http://localhost:9090/fhir", config.MCSD.QueryDirectory.FHIRBaseURL)

	// Check map values
	require.Contains(t, config.MCSD.AdministrationDirectories, "test-org")
	assert.Equal(t, "https://test.example.org/fhir", config.MCSD.AdministrationDirectories["test-org"].FHIRBaseURL)
}

func TestLoadConfig_FromEnvironmentVariables(t *testing.T) {
	// Set environment variables

	t.Setenv("KNPT_NUTS_ENABLED", "false")
	t.Setenv("KNPT_MCSDADMIN_FHIRBASEURL", "http://env-test:8080/fhir")

	config, err := LoadConfig()
	require.NoError(t, err)

	// Environment variables should override defaults
	assert.False(t, config.Nuts.Enabled)
	assert.Equal(t, "http://env-test:8080/fhir", config.MCSDAdmin.FHIRBaseURL)
}

func TestLoadConfig_EnvOverridesYAML(t *testing.T) {
	// Create config directory and file
	tempDir := t.TempDir()
	configDir := filepath.Join(tempDir, "config")
	err := os.MkdirAll(configDir, 0755)
	require.NoError(t, err)

	yamlContent := `
nuts:
  enabled: true
mcsdadmin:
  fhirbaseurl: "http://yaml:8080/fhir"
`

	configFile := filepath.Join(configDir, "knooppunt.yml")
	err = os.WriteFile(configFile, []byte(yamlContent), 0644)
	require.NoError(t, err)

	// Change to temp directory so config/knooppunt.yml is found
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer os.Chdir(originalDir)

	err = os.Chdir(tempDir)
	require.NoError(t, err)

	// Set environment variables to override YAML
	t.Setenv("KNPT_NUTS_ENABLED", "false")
	t.Setenv("KNPT_MCSDADMIN_FHIRBASEURL", "http://env:8080/fhir")

	config, err := LoadConfig()
	require.NoError(t, err)

	// Environment should override YAML
	assert.False(t, config.Nuts.Enabled)                                  // env override
	assert.Equal(t, "http://env:8080/fhir", config.MCSDAdmin.FHIRBaseURL) // env override
}
