package mcsdadmin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		component, err := New(Config{FHIRBaseURL: "http://fhir.example/fhir"})
		require.NoError(t, err)
		assert.NotNil(t, component)
	})
	t.Run("missing fhirbaseurl", func(t *testing.T) {
		component, err := New(Config{})
		require.Error(t, err)
		assert.Nil(t, component)
		assert.Contains(t, err.Error(), "mcsdadmin.fhirbaseurl must be configured")
	})
}
