// Code generated from the RelayIM goctl runtime bridge template. DO NOT EDIT.

package httpgen

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/config"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/handler"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/svc"
	contracttypes "github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/types"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
)

type Scope string

type OfflineMessageResponse = contracttypes.OfflineMessageResponse
type OfflinePullResponse = contracttypes.OfflinePullResponse
type SummaryPageResponse = contracttypes.SummaryPageResponse
type SessionSummary = contracttypes.SessionSummary
type ReadWindowResponse = contracttypes.ReadWindowResponse
type NotificationMarkResponse = contracttypes.NotificationMarkResponse

const (
	ScopeUser      Scope = "user"
	ScopeOffline   Scope = "offline"
	ScopeGateway   Scope = "gateway"
)

func Routes(scope Scope, runtime http.Handler) []rest.Route {
	if runtime == nil {
		panic("RelayIM generated runtime adapter is required")
	}
	contractServer, err := rest.NewServer(rest.RestConf{
		ServiceConf: service.ServiceConf{Name: "relayim-contract-routes", Mode: service.TestMode},
		Host:        "127.0.0.1",
		Port:        1,
		Middlewares: rest.MiddlewaresConf{},
	})
	if err != nil {
		panic(fmt.Sprintf("initialize RelayIM generated routes: %v", err))
	}
	handler.RegisterHandlers(contractServer, svc.NewServiceContext(config.Config{}, runtime))
	all := contractServer.Routes()
	routes := make([]rest.Route, 0, len(all))
	for _, route := range all {
		if owns(scope, route.Path) {
			switch route.Path {
			case "/api/offline/messages", "/api/offline/messages/ack", "/api/offline/historical/messages":
				route.Handler = wireid.NormalizeOfflineRequest(route.Handler)
			}
			routes = append(routes, route)
		}
	}
	return routes
}

func Register(server *rest.Server, scope Scope, runtime http.Handler) {
	for _, route := range Routes(scope, runtime) {
		if route.Path == "/api/user/chat/upload" {
			server.AddRoute(route, rest.WithMaxBytes(chatmsg.MaxUpload), rest.WithTimeout(chatmsg.UploadTimeout))
		} else {
			server.AddRoute(route)
		}
	}
	server.AddRoutes([]rest.Route{
		{Method: http.MethodGet, Path: "/healthz", Handler: runtime.ServeHTTP},
		{Method: http.MethodGet, Path: "/readyz", Handler: runtime.ServeHTTP},
	})
}

func owns(scope Scope, path string) bool {
	switch scope {
	case ScopeGateway:
		return true
	case ScopeUser:
		return strings.HasPrefix(path, "/api/user/") || strings.HasPrefix(path, "/api/contact/") || strings.HasPrefix(path, "/api/group")
	case ScopeOffline:
		return strings.HasPrefix(path, "/api/offline/")
	default:
		panic(fmt.Sprintf("unknown RelayIM HTTP scope %q", scope))
	}
}
