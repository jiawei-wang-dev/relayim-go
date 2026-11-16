package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/discovery"
	"github.com/jiawei-wang-dev/relayim-go/common/health"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/restserver"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen"
	"github.com/jiawei-wang-dev/relayim-go/service/gateway"
	gatewayconfig "github.com/jiawei-wang-dev/relayim-go/service/gateway/config"
	redis "github.com/redis/go-redis/v9"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "gateway stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	config, err := gatewayconfig.Load()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("gateway")
	if err != nil {
		return err
	}
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("Redis dependency initialization failed")
	}
	keys, _ := auth.NewKeyBuilder(config.RedisNamespace)
	sessions, _ := auth.NewRedisStore(redisClient, keys)
	tokens, _ := auth.NewManager(config.JWT)
	signer, _ := auth.NewIdentitySigner(config.IdentitySecret, time.Minute)
	source, err := discovery.NewEtcdSource(config.EtcdEndpoints, 5*time.Second)
	if err != nil {
		return err
	}
	resolver, err := discovery.NewResolver(ctx, "/relayim/services/user-api", source)
	if err != nil {
		return err
	}
	defer resolver.Close()
	offlineResolver, err := discovery.NewResolver(ctx, "/relayim/services/offline-api", source)
	if err != nil {
		return err
	}
	defer offlineResolver.Close()
	redPacketResolver, err := discovery.NewResolver(ctx, "/relayim/services/redpacket-api", source)
	if err != nil {
		return err
	}
	defer redPacketResolver.Close()
	handler, err := gateway.New(config.Gateway, tokens, sessions, signer, []gateway.Route{{Prefix: "/api/user", Resolver: resolver}, {Prefix: "/api/contact", Resolver: resolver}, {Prefix: "/api/group", Resolver: resolver}, {Prefix: "/api/offline", Resolver: offlineResolver}, {Prefix: "/api/chat/redPacket", Resolver: redPacketResolver}})
	if err != nil {
		return err
	}
	defer handler.Close()
	server, err := restserver.New("relayim-gateway", config.ListenAddr, 15*time.Second)
	if err != nil {
		return err
	}
	httpgen.Register(server.Server(), httpgen.ScopeGateway, health.GateReadiness(handler, map[string]health.Checker{"redis": sessions.Ping}, 2*time.Second))
	if err = server.EnableMetrics(metric); err != nil {
		return err
	}
	serveErrors := server.Start()
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword, config.JWT.SigningKey, config.IdentitySecret}})
	logger.Info(ctx, "RelayIM Gateway started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	var triggerErr error
	select {
	case <-ctx.Done():
	case err = <-serveErrors:
		triggerErr = err
	}
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancelShutdown()
	return errors.Join(triggerErr, server.Shutdown(shutdownCtx))
}
