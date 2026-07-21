package service

import (
	"errors"
	"net/url"

	"github.com/jiawei-wang-dev/relayim-go/common/discovery"
)

type DiscoveryRealtimeLocator struct{ resolver *discovery.Resolver }

func NewDiscoveryRealtimeLocator(resolver *discovery.Resolver) (*DiscoveryRealtimeLocator, error) {
	if resolver == nil {
		return nil, errors.New("realtime resolver is required")
	}
	return &DiscoveryRealtimeLocator{resolver}, nil
}
func (l *DiscoveryRealtimeLocator) Locate(key string) (string, error) {
	node, err := l.resolver.Stable(key)
	if err != nil {
		return "", err
	}
	value, err := url.Parse(node.Address)
	if err != nil || value.Scheme == "" || value.Host == "" || (value.Scheme != "ws" && value.Scheme != "wss") {
		return "", errors.New("discovered realtime URI is invalid")
	}
	return value.String(), nil
}
