package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	register "github.com/jiawei-wang-dev/relayim-go/common/etcd"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	"github.com/jiawei-wang-dev/relayim-go/service/realtime"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	redis "github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "realtime stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	config, err := realtime.LoadConfig()
	if err != nil {
		return err
	}
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword, config.JWT.SigningKey}})
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
	defer checkCancel()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("Realtime Redis dependency initialization failed")
	}
	keys, err := auth.NewKeyBuilder(config.RedisNamespace)
	if err != nil {
		return err
	}
	sessions, err := auth.NewRedisStore(redisClient, keys)
	if err != nil {
		return err
	}
	tokens, err := auth.NewManager(config.JWT)
	if err != nil {
		return err
	}
	authenticator, err := realtime.NewAuthenticator(tokens, sessions, config.AllowQueryToken)
	if err != nil {
		return err
	}
	routes, err := realtime.NewRedisRouteStore(redisClient, config.RedisNamespace)
	if err != nil {
		return err
	}
	generator, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	rpcConn, err := grpc.NewClient(config.UserRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return errors.New("User RPC dependency initialization failed")
	}
	defer rpcConn.Close()
	rpcCheckCtx, rpcCheckCancel := context.WithTimeout(ctx, 5*time.Second)
	_, rpcCheckErr := grpc_health_v1.NewHealthClient(rpcConn).Check(rpcCheckCtx, &grpc_health_v1.HealthCheckRequest{})
	rpcCheckCancel()
	if rpcCheckErr != nil {
		return errors.New("User RPC dependency initialization failed")
	}
	validator, err := realtime.NewGRPCValidator(pb.NewUserRpcClient(rpcConn))
	if err != nil {
		return err
	}
	messageHandler, err := realtime.NewMessageHandler(validator, realtime.UnavailablePublisher{}, generator, config.RPCTimeout)
	if err != nil {
		return err
	}
	manager := realtime.NewChannelManager()
	realtimeServer, err := realtime.NewServer(config, authenticator, manager, routes, messageHandler, generator)
	if err != nil {
		return err
	}
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/services/realtime/" + config.NodeID, AdvertiseAddr: config.AdvertiseAddr, RegistrationValue: config.PublicWSURL, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	httpServer := &http.Server{Addr: config.ListenAddr, Handler: realtimeServer.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 0, WriteTimeout: 0, IdleTimeout: 60 * time.Second}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- httpServer.ListenAndServe() }()
	logger.Info(ctx, "RelayIM Realtime started", logsafe.Field{Key: "node_id", Value: config.NodeID}, logsafe.Field{Key: "address", Value: config.ListenAddr})
	select {
	case <-ctx.Done():
	case err = <-serveErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case err = <-registrar.Errors():
		if err != nil {
			realtimeServer.SetReady(false)
			return err
		}
	}
	realtimeServer.SetReady(false)
	realtimeServer.Shutdown()
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancel()
	if err = httpServer.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return nil
}
