package verification

import (
	"context"
	"strings"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, *CaptureSender) {
	t.Helper()
	sender := NewCaptureSender()
	service, err := NewService(Config{TTL: time.Minute, SendInterval: 10 * time.Second, MaxAttempts: 3, HashPepper: strings.Repeat("p", 32)}, NewMemoryStore(), sender)
	if err != nil {
		t.Fatal(err)
	}
	return service, sender
}
func TestCodeIsOneTimeAndPurposeBound(t *testing.T) {
	service, sender := newTestService(t)
	ctx := context.Background()
	if _, err := service.Send(ctx, "A@example.com", PurposeRegister); err != nil {
		t.Fatal(err)
	}
	code := sender.Code("a@example.com", PurposeRegister)
	if code == "123456" || len(code) != 6 {
		t.Fatalf("code is not random six digits: %q", code)
	}
	if service.Verify(ctx, "a@example.com", PurposeLogin, code) == nil {
		t.Fatal("code crossed purpose boundary")
	}
	if err := service.Verify(ctx, "a@example.com", PurposeRegister, code); err != nil {
		t.Fatal(err)
	}
	if service.Verify(ctx, "a@example.com", PurposeRegister, code) == nil {
		t.Fatal("code was reusable")
	}
}
func TestCodeSendRateLimit(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	if _, err := service.Send(ctx, "a@example.com", PurposeLogin); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Send(ctx, "a@example.com", PurposeLogin); err != ErrTooFrequent {
		t.Fatalf("second send = %v", err)
	}
}
func TestCodeExpiresAndStopsAfterMaximumAttempts(t *testing.T) {
	sender := NewCaptureSender()
	store := NewMemoryStore()
	now := time.Now()
	store.now = func() time.Time { return now }
	service, err := NewService(Config{TTL: time.Minute, SendInterval: 10 * time.Second, MaxAttempts: 2, HashPepper: strings.Repeat("p", 32)}, store, sender)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, _ = service.Send(ctx, "a@example.com", PurposeLogin)
	code := sender.Code("a@example.com", PurposeLogin)
	if service.Verify(ctx, "a@example.com", PurposeLogin, "000000") == nil {
		t.Fatal("wrong code accepted")
	}
	if service.Verify(ctx, "a@example.com", PurposeLogin, "000001") == nil {
		t.Fatal("second wrong code accepted")
	}
	if service.Verify(ctx, "a@example.com", PurposeLogin, code) == nil {
		t.Fatal("code survived maximum attempts")
	}
	now = now.Add(2 * time.Minute)
	store.values = map[string]memoryCode{}
	_, _ = service.Send(ctx, "b@example.com", PurposeLogin)
	expired := sender.Code("b@example.com", PurposeLogin)
	now = now.Add(2 * time.Minute)
	if service.Verify(ctx, "b@example.com", PurposeLogin, expired) == nil {
		t.Fatal("expired code accepted")
	}
}
