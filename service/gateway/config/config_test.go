package config

import "testing"

func TestLoadRejectsMalformedDuration(t *testing.T) {
	t.Setenv("RELAYIM_GATEWAY_REQUEST_TIMEOUT", "soon")
	if _, err := Load(); err == nil {
		t.Fatal("malformed duration was silently defaulted")
	}
}
