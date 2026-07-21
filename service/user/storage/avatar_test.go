package storage

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakePresigner struct {
	key string
	err error
}

func (f *fakePresigner) PresignPut(_ context.Context, _ string, key string, _ time.Duration) (string, error) {
	f.key = key
	return "http://minio:9000/upload-signature", f.err
}
func (*fakePresigner) Ping(context.Context) error { return nil }
func testConfig() Config {
	return Config{Endpoint: "minio:9000", AccessKey: "relayim", SecretKey: "relayim-secret", Bucket: "relayim", PublicURL: "http://localhost:9000", PresignTTL: 5 * time.Minute, MaxBytes: 1024, AllowedExtensions: []string{".png", ".jpg"}}
}
func TestPresignUsesServerOwnedUserNamespace(t *testing.T) {
	fake := &fakePresigner{}
	service, err := NewService(testConfig(), fake)
	if err != nil {
		t.Fatal(err)
	}
	target, err := service.PresignAvatar(context.Background(), 42, "face.PNG", 100)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fake.key, "avatar/42/") || !strings.HasSuffix(fake.key, ".png") {
		t.Fatalf("unsafe key %q", fake.key)
	}
	if _, err = service.ValidateAvatarURI(42, target.DownloadURL); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ValidateAvatarURI(7, target.DownloadURL); err != ErrForeignObject {
		t.Fatalf("foreign object = %v", err)
	}
}
func TestPresignRejectsTraversalTypeAndSize(t *testing.T) {
	service, _ := NewService(testConfig(), &fakePresigner{})
	for _, name := range []string{"../face.png", "face.exe", "a/b.png"} {
		if _, err := service.PresignAvatar(context.Background(), 1, name, 10); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if _, err := service.PresignAvatar(context.Background(), 1, "face.png", 1025); err == nil {
		t.Fatal("accepted oversized avatar")
	}
}
