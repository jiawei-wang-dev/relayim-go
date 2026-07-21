package etcd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
	clientv3 "go.etcd.io/etcd/client/v3"
)

type fakeLeaseClient struct {
	keepAlive chan *clientv3.LeaseKeepAliveResponse
	putErr    error
	putKey    string
	putValue  string
	revoked   clientv3.LeaseID
	closed    int
}

func (c *fakeLeaseClient) Grant(context.Context, int64) (*clientv3.LeaseGrantResponse, error) {
	return &clientv3.LeaseGrantResponse{ID: 42}, nil
}

func (c *fakeLeaseClient) Put(_ context.Context, key, value string, _ ...clientv3.OpOption) (*clientv3.PutResponse, error) {
	c.putKey = key
	c.putValue = value
	return &clientv3.PutResponse{}, c.putErr
}

func (c *fakeLeaseClient) KeepAlive(context.Context, clientv3.LeaseID) (<-chan *clientv3.LeaseKeepAliveResponse, error) {
	return c.keepAlive, nil
}

func (c *fakeLeaseClient) Revoke(_ context.Context, id clientv3.LeaseID) (*clientv3.LeaseRevokeResponse, error) {
	c.revoked = id
	return &clientv3.LeaseRevokeResponse{}, nil
}

func (c *fakeLeaseClient) Close() error {
	c.closed++
	return nil
}

func validRegisterOptions() RegisterOptions {
	return RegisterOptions{
		Endpoints:       []string{"127.0.0.1:2379"},
		ServiceKey:      "/relayim/services/foundation",
		AdvertiseAddr:   "127.0.0.1:8080",
		LeaseTTL:        10 * time.Second,
		DialTimeout:     time.Second,
		ShutdownTimeout: time.Second,
	}
}

func TestRegisterServiceLifecycle(t *testing.T) {
	client := &fakeLeaseClient{keepAlive: make(chan *clientv3.LeaseKeepAliveResponse)}
	registrar, err := RegisterServiceWithFactory(context.Background(), validRegisterOptions(), func(clientv3.Config) (leaseClient, error) {
		return client, nil
	})
	testutil.NoError(t, err)
	testutil.Equal(t, "/relayim/services/foundation/127.0.0.1:8080", registrar.Key())
	testutil.Equal(t, registrar.Key(), client.putKey)
	testutil.Equal(t, "127.0.0.1:8080", client.putValue)

	client.keepAlive <- &clientv3.LeaseKeepAliveResponse{ID: 42, TTL: 10}
	testutil.NoError(t, registrar.Close())
	testutil.NoError(t, registrar.Close())
	testutil.Equal(t, clientv3.LeaseID(42), client.revoked)
	testutil.Equal(t, 1, client.closed)
}

func TestRPCNamespaceIsAccepted(t *testing.T) {
	options := validRegisterOptions()
	options.ServiceKey = "/relayim/rpc/user"
	if err := options.Validate(); err != nil {
		t.Fatalf("RPC service key rejected: %v", err)
	}
}

func TestRegistrationValueCanExposePublicWSURL(t *testing.T) {
	options := validRegisterOptions()
	options.ServiceKey = "/relayim/services/realtime/node-a"
	options.RegistrationValue = "wss://relayim.example/ws/chat"
	client := &fakeLeaseClient{keepAlive: make(chan *clientv3.LeaseKeepAliveResponse)}
	registrar, err := RegisterServiceWithFactory(context.Background(), options, func(clientv3.Config) (leaseClient, error) { return client, nil })
	testutil.NoError(t, err)
	testutil.Equal(t, options.RegistrationValue, client.putValue)
	testutil.NoError(t, registrar.Close())
}

func TestRegisterServiceReturnsInitializationError(t *testing.T) {
	wantErr := errors.New("TLS material is invalid")
	registrar, err := RegisterServiceWithFactory(context.Background(), validRegisterOptions(), func(clientv3.Config) (leaseClient, error) {
		return nil, wantErr
	})
	if registrar != nil {
		t.Fatal("registrar must be nil after client initialization failure")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("initialization error was not wrapped: %v", err)
	}
}

func TestRegisterServiceRevokesLeaseWhenRegistrationFails(t *testing.T) {
	wantErr := errors.New("etcd rejected registration")
	client := &fakeLeaseClient{
		keepAlive: make(chan *clientv3.LeaseKeepAliveResponse),
		putErr:    wantErr,
	}
	registrar, err := RegisterServiceWithFactory(context.Background(), validRegisterOptions(), func(clientv3.Config) (leaseClient, error) {
		return client, nil
	})
	if registrar != nil {
		t.Fatal("registrar must be nil after registration failure")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("registration error was not wrapped: %v", err)
	}
	testutil.Equal(t, clientv3.LeaseID(42), client.revoked)
	testutil.Equal(t, 1, client.closed)
}

func TestRegisterOptionsRejectUnreachableAdvertiseAddress(t *testing.T) {
	options := validRegisterOptions()
	options.AdvertiseAddr = "0.0.0.0:8080"
	testutil.Error(t, options.Validate())
}
