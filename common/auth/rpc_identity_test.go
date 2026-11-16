package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"
)

func TestRPCIdentityBindsMethodAndRequestBytes(t *testing.T) {
	signer, err := NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	const method = "/user.UserRpc/ReserveMessageIdentity"
	payload := []byte("canonical event")
	identity := Identity{UserID: 42, SessionID: "session"}
	outgoing, err := signer.SignRPC(context.Background(), method, payload, identity)
	if err != nil {
		t.Fatal(err)
	}
	values, _ := metadata.FromOutgoingContext(outgoing)
	incoming := metadata.NewIncomingContext(context.Background(), values)
	if got, err := signer.VerifyRPC(incoming, method, payload); err != nil || got != identity {
		t.Fatalf("identity=%+v err=%v", got, err)
	}
	if _, err := signer.VerifyRPC(incoming, method, []byte("changed event")); err == nil {
		t.Fatal("changed request kept a valid signature")
	}
	if _, err := signer.VerifyRPC(incoming, "/user.UserRpc/Other", payload); err == nil {
		t.Fatal("different RPC method kept a valid signature")
	}
}
