package svc

import "github.com/jiawei-wang-dev/relayim-go/service/user/rpc/generated/internal/config"

type ServiceContext struct {
	Config config.Config
}

func NewServiceContext(c config.Config) *ServiceContext {
	return &ServiceContext{
		Config: c,
	}
}
