package config

import "testing"

func TestLoadRejectsMalformedEnvironment(t *testing.T) {
	t.Setenv("RELAYIM_BCRYPT_COST", "not-a-number")
	if _, err := Load(); err == nil {
		t.Fatal("malformed integer was silently defaulted")
	}
}
