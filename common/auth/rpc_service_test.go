package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestServiceRPCSignatureRejectsTamperingAndStaleCredentials(t *testing.T) {
	signer, _ := NewIdentitySigner(strings.Repeat("k", 32), time.Minute)
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	signer.now = func() time.Time { return now }
	const method = "/user.UserRpc/GetGroupMemberIds"
	var signed context.Context
	err := signer.UnaryServiceClient("message-worker")(context.Background(), method, wrapperspb.Int64(12), nil, nil,
		func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
			md, _ := metadata.FromOutgoingContext(ctx)
			signed = metadata.NewIncomingContext(context.Background(), md)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	server := signer.UnaryServiceServer(func(service, name string) bool { return service == "message-worker" && name == method })
	for _, test := range []struct {
		name, method string
		ctx          context.Context
		request      int64
		want         codes.Code
	}{
		{"valid", method, signed, 12, codes.OK},
		{"unsigned", method, context.Background(), 12, codes.Unauthenticated},
		{"body_changed", method, signed, 13, codes.Unauthenticated},
		{"method_changed", method + "Other", signed, 12, codes.Unauthenticated},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			_, err := server(test.ctx, wrapperspb.Int64(test.request), &grpc.UnaryServerInfo{FullMethod: test.method}, func(context.Context, any) (any, error) { called = true; return nil, nil })
			if status.Code(err) != test.want || called != (test.want == codes.OK) {
				t.Fatalf("called=%v error=%v", called, err)
			}
		})
	}
	md, _ := metadata.FromIncomingContext(signed)
	for _, key := range []string{rpcServiceHeader, rpcTimeHeader, rpcSignatureHeader} {
		duplicate := md.Copy()
		duplicate.Append(key, md.Get(key)[0])
		if _, err := server(metadata.NewIncomingContext(context.Background(), duplicate), wrapperspb.Int64(12), &grpc.UnaryServerInfo{FullMethod: method}, nil); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("duplicate %s accepted: %v", key, err)
		}
	}
	if _, err := signer.UnaryServiceServer(func(string, string) bool { return false })(signed, wrapperspb.Int64(12), &grpc.UnaryServerInfo{FullMethod: method}, nil); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("role not denied: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := server(signed, wrapperspb.Int64(12), &grpc.UnaryServerInfo{FullMethod: method}, nil); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("stale signature accepted: %v", err)
	}
}
