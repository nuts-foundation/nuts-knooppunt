package cmd

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	var logs bytes.Buffer
	originalLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(originalLogger) })
	return &logs
}

func TestLogRemovedSettings(t *testing.T) {
	const warning = "The mCSD update client (mcsd) was removed"

	t.Run("mcsd in YAML", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "config"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config", "knooppunt.yml"), []byte("mcsd:\n  enabled: true\n"), 0644))
		t.Chdir(dir)
		config, err := LoadConfig()
		require.NoError(t, err)
		logs := captureLogs(t)

		logRemovedSettings(t.Context(), config)

		assert.Contains(t, logs.String(), "level=WARN")
		assert.Contains(t, logs.String(), warning)
	})
	t.Run("mcsd in environment", func(t *testing.T) {
		t.Setenv("KNPT_MCSD_ENABLED", "true")
		config, err := LoadConfig()
		require.NoError(t, err)
		logs := captureLogs(t)

		logRemovedSettings(t.Context(), config)

		assert.Contains(t, logs.String(), "level=WARN")
		assert.Contains(t, logs.String(), warning)
	})
	t.Run("only mcsdadmin", func(t *testing.T) {
		t.Setenv("KNPT_MCSDADMIN_ENABLED", "true")
		config, err := LoadConfig()
		require.NoError(t, err)
		logs := captureLogs(t)

		logRemovedSettings(t.Context(), config)

		assert.Empty(t, logs.String())
	})
}

func TestLogDisabled(t *testing.T) {
	t.Run("not configured", func(t *testing.T) {
		logs := captureLogs(t)

		logDisabled(t.Context(), "MITZ", "mitz", false)

		assert.Contains(t, logs.String(), "level=INFO")
		assert.Contains(t, logs.String(), "MITZ component is disabled")
	})
	t.Run("configured", func(t *testing.T) {
		logs := captureLogs(t)

		logDisabled(t.Context(), "MITZ", "mitz", true)

		assert.Contains(t, logs.String(), "level=WARN")
		assert.Contains(t, logs.String(), "Set mitz.enabled to true")
	})
}
