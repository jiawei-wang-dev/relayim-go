package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"

	"google.golang.org/grpc/metadata"
)

func rpcIdentityRequest(method string, payload []byte) *http.Request {
	digest := sha256.Sum256(payload)
	return &http.Request{Method: http.MethodPost, URL: &url.URL{Path: method + "/" + hex.EncodeToString(digest[:])}, Header: make(http.Header)}
}

func (s *IdentitySigner) SignRPC(ctx context.Context, method string, payload []byte, identity Identity) (context.Context, error) {
	request := rpcIdentityRequest(method, payload)
	if err := s.Inject(request, identity); err != nil {
		return ctx, err
	}
	for _, key := range []string{HeaderUserID, HeaderSessionID, HeaderTimestamp, HeaderSignature} {
		ctx = metadata.AppendToOutgoingContext(ctx, key, request.Header.Get(key))
	}
	return ctx, nil
}

func (s *IdentitySigner) VerifyRPC(ctx context.Context, method string, payload []byte) (Identity, error) {
	request := rpcIdentityRequest(method, payload)
	for _, key := range []string{HeaderUserID, HeaderSessionID, HeaderTimestamp, HeaderSignature} {
		if values := metadata.ValueFromIncomingContext(ctx, key); len(values) == 1 {
			request.Header.Set(key, values[0])
		}
	}
	return s.Verify(request)
}
