package cmd

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLogDisabled(t *testing.T) {
	captureLogs := func(t *testing.T) *bytes.Buffer {
		var logs bytes.Buffer
		originalLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		t.Cleanup(func() { slog.SetDefault(originalLogger) })
		return &logs
	}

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
