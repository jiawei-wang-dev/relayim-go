package logsafe_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
)

func TestLoggerDoesNotEmitSensitiveValues(t *testing.T) {
	const (
		password = "correct-horse-battery-staple"
		token    = "access-token-value"
	)
	var output bytes.Buffer
	logger := logsafe.New(&output, logsafe.Options{Level: slog.LevelDebug, Secrets: []string{password}})
	logger.Error(context.Background(), "dependency failed with "+password,
		logsafe.Field{Key: "accessToken", Value: token},
		logsafe.Field{Key: "error", Value: errors.New("dsn password=" + password)},
		logsafe.Field{Key: "request", Value: map[string]any{
			"verification_code": "123456",
			"operation":         "login",
		}},
	)

	logged := output.String()
	for _, sensitiveValue := range []string{password, token, "123456"} {
		if strings.Contains(logged, sensitiveValue) {
			t.Fatalf("sensitive value was logged: %q", sensitiveValue)
		}
	}
	if !strings.Contains(logged, logsafe.Redacted) {
		t.Fatal("redaction marker is absent")
	}
	if !strings.Contains(logged, "login") {
		t.Fatal("non-sensitive diagnostic value was removed")
	}
}
