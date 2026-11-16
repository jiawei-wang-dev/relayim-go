package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	rpcServiceHeader   = "x-relayim-rpc-service"
	rpcTimeHeader      = "x-relayim-rpc-timestamp"
	rpcSignatureHeader = "x-relayim-rpc-signature"
)

func rpcPayload(request any) ([]byte, error) {
	message, ok := request.(proto.Message)
	if !ok {
		return nil, status.Error(codes.Internal, "invalid RPC message")
	}
	return (proto.MarshalOptions{Deterministic: true}).Marshal(message)
}

func (s *IdentitySigner) rpcServiceSignature(service, method, timestamp string, payload []byte) []byte {
	digest := sha256.Sum256(payload)
	mac := hmac.New(sha256.New, s.secret)
	// Domain-separated from HTTP/user signatures. Workers use a service
	// principal, never an invented authenticated end-user identity.
	_, _ = fmt.Fprintf(mac, "relayim-service-rpc-v1\n%s\n%s\n%s\n%x", service, method, timestamp, digest)
	return mac.Sum(nil)
}

func (s *IdentitySigner) UnaryServiceClient(service string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, request, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		payload, err := rpcPayload(request)
		if err != nil {
			return err
		}
		timestamp := strconv.FormatInt(s.now().UTC().Unix(), 10)
		md, _ := metadata.FromOutgoingContext(ctx)
		md = md.Copy()
		md.Set(rpcServiceHeader, service)
		md.Set(rpcTimeHeader, timestamp)
		md.Set(rpcSignatureHeader, hex.EncodeToString(s.rpcServiceSignature(service, method, timestamp, payload)))
		return invoke(metadata.NewOutgoingContext(ctx, md), method, request, reply, cc, opts...)
	}
}

func (s *IdentitySigner) UnaryServiceServer(allow func(string, string) bool) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		// Health contains no business data and is used by startup probes.
		if info.FullMethod == "/grpc.health.v1.Health/Check" {
			return handler(ctx, request)
		}
		md, _ := metadata.FromIncomingContext(ctx)
		one := func(key string) string {
			values := md.Get(key)
			if len(values) == 1 {
				return values[0]
			}
			return ""
		}
		service, timestamp := one(rpcServiceHeader), one(rpcTimeHeader)
		unix, err := strconv.ParseInt(timestamp, 10, 64)
		age := s.now().UTC().Sub(time.Unix(unix, 0))
		if err != nil || service == "" || age < -s.maxAge || age > s.maxAge {
			return nil, status.Error(codes.Unauthenticated, "invalid RPC service credentials")
		}
		payload, err := rpcPayload(request)
		if err != nil {
			return nil, err
		}
		signature, err := hex.DecodeString(one(rpcSignatureHeader))
		if err != nil || !hmac.Equal(signature, s.rpcServiceSignature(service, info.FullMethod, timestamp, payload)) {
			return nil, status.Error(codes.Unauthenticated, "invalid RPC service credentials")
		}
		if allow == nil || !allow(service, info.FullMethod) {
			return nil, status.Error(codes.PermissionDenied, "RPC service is not authorized")
		}
		return handler(ctx, request)
	}
}
