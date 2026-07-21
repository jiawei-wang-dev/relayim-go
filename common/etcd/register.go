package etcd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

type RegisterOptions struct {
	Endpoints         []string
	ServiceKey        string
	AdvertiseAddr     string
	RegistrationValue string
	LeaseTTL          time.Duration
	DialTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

func (o RegisterOptions) Validate() error {
	if len(o.Endpoints) == 0 {
		return errors.New("etcd endpoints must not be empty")
	}
	for _, endpoint := range o.Endpoints {
		if strings.TrimSpace(endpoint) == "" {
			return errors.New("etcd endpoint must not be blank")
		}
	}
	if !strings.HasPrefix(o.ServiceKey, "/relayim/services/") && !strings.HasPrefix(o.ServiceKey, "/relayim/rpc/") {
		return fmt.Errorf("etcd service key %q must start with /relayim/services/ or /relayim/rpc/", o.ServiceKey)
	}
	host, port, err := net.SplitHostPort(o.AdvertiseAddr)
	if err != nil || host == "" || port == "" {
		return fmt.Errorf("etcd advertise address %q must be host:port", o.AdvertiseAddr)
	}
	if host == "0.0.0.0" || host == "::" {
		return fmt.Errorf("etcd advertise address %q is not reachable by peers", o.AdvertiseAddr)
	}
	if strings.ContainsAny(o.RegistrationValue, "\r\n") {
		return errors.New("etcd registration value must not contain line breaks")
	}
	if o.LeaseTTL < time.Second {
		return errors.New("etcd lease TTL must be at least 1s")
	}
	if o.DialTimeout <= 0 {
		return errors.New("etcd dial timeout must be positive")
	}
	if o.ShutdownTimeout <= 0 {
		return errors.New("etcd shutdown timeout must be positive")
	}
	return nil
}

type leaseClient interface {
	Grant(context.Context, int64) (*clientv3.LeaseGrantResponse, error)
	Put(context.Context, string, string, ...clientv3.OpOption) (*clientv3.PutResponse, error)
	KeepAlive(context.Context, clientv3.LeaseID) (<-chan *clientv3.LeaseKeepAliveResponse, error)
	Revoke(context.Context, clientv3.LeaseID) (*clientv3.LeaseRevokeResponse, error)
	Close() error
}

type ClientFactory func(clientv3.Config) (leaseClient, error)

type Registrar struct {
	client          leaseClient
	leaseID         clientv3.LeaseID
	fullKey         string
	shutdownTimeout time.Duration
	cancel          context.CancelFunc
	errors          chan error
	closeOnce       sync.Once
	closeErr        error
	wg              sync.WaitGroup
}

func RegisterService(ctx context.Context, options RegisterOptions) (*Registrar, error) {
	return RegisterServiceWithFactory(ctx, options, func(config clientv3.Config) (leaseClient, error) {
		return clientv3.New(config)
	})
}

func RegisterServiceWithFactory(ctx context.Context, options RegisterOptions, factory ClientFactory) (*Registrar, error) {
	if ctx == nil {
		return nil, errors.New("register etcd service: context is nil")
	}
	if err := options.Validate(); err != nil {
		return nil, fmt.Errorf("register etcd service: %w", err)
	}
	if factory == nil {
		return nil, errors.New("register etcd service: client factory is nil")
	}
	client, err := factory(clientv3.Config{Endpoints: options.Endpoints, DialTimeout: options.DialTimeout})
	if err != nil {
		return nil, fmt.Errorf("initialize etcd client: %w", err)
	}
	if client == nil {
		return nil, errors.New("initialize etcd client: factory returned nil client")
	}
	return registerWithClient(ctx, options, client)
}

func registerWithClient(parent context.Context, options RegisterOptions, client leaseClient) (*Registrar, error) {
	ctx, cancel := context.WithCancel(parent)
	cleanupClient := func(base error) (*Registrar, error) {
		cancel()
		return nil, errors.Join(base, client.Close())
	}

	lease, err := client.Grant(ctx, int64(options.LeaseTTL/time.Second))
	if err != nil {
		return cleanupClient(fmt.Errorf("grant etcd lease: %w", err))
	}
	cleanupLease := func(base error) (*Registrar, error) {
		cancel()
		cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), options.ShutdownTimeout)
		defer cleanupCancel()
		_, revokeErr := client.Revoke(cleanupContext, lease.ID)
		return nil, errors.Join(base, revokeErr, client.Close())
	}
	fullKey := strings.TrimRight(options.ServiceKey, "/") + "/" + options.AdvertiseAddr
	value := options.RegistrationValue
	if value == "" {
		value = options.AdvertiseAddr
	}
	if _, err := client.Put(ctx, fullKey, value, clientv3.WithLease(lease.ID)); err != nil {
		return cleanupLease(fmt.Errorf("put etcd registration %q: %w", fullKey, err))
	}
	keepAlive, err := client.KeepAlive(ctx, lease.ID)
	if err != nil {
		return cleanupLease(fmt.Errorf("start etcd keepalive for %q: %w", fullKey, err))
	}

	registrar := &Registrar{
		client:          client,
		leaseID:         lease.ID,
		fullKey:         fullKey,
		shutdownTimeout: options.ShutdownTimeout,
		cancel:          cancel,
		errors:          make(chan error, 1),
	}
	registrar.wg.Add(1)
	go registrar.monitorKeepAlive(ctx, keepAlive)
	return registrar, nil
}

func (r *Registrar) monitorKeepAlive(ctx context.Context, keepAlive <-chan *clientv3.LeaseKeepAliveResponse) {
	defer r.wg.Done()
	defer close(r.errors)
	for {
		select {
		case <-ctx.Done():
			return
		case response, ok := <-keepAlive:
			if !ok {
				select {
				case r.errors <- fmt.Errorf("etcd keepalive closed for %q", r.fullKey):
				default:
				}
				return
			}
			if response == nil || response.TTL <= 0 {
				select {
				case r.errors <- fmt.Errorf("etcd keepalive returned an invalid lease for %q", r.fullKey):
				default:
				}
				return
			}
		}
	}
}

func (r *Registrar) Errors() <-chan error {
	if r == nil {
		closed := make(chan error)
		close(closed)
		return closed
	}
	return r.errors
}

func (r *Registrar) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		r.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), r.shutdownTimeout)
		defer cancel()
		_, revokeErr := r.client.Revoke(ctx, r.leaseID)
		clientErr := r.client.Close()
		r.wg.Wait()
		r.closeErr = errors.Join(revokeErr, clientErr)
	})
	return r.closeErr
}

func (r *Registrar) Key() string {
	if r == nil {
		return ""
	}
	return r.fullKey
}
