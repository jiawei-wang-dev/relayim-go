package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	register "github.com/jiawei-wang-dev/relayim-go/common/etcd"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
	userrpc "github.com/jiawei-wang-dev/relayim-go/service/user/rpc"
	rpcconfig "github.com/jiawei-wang-dev/relayim-go/service/user/rpc/config"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	redis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/proc"
	coreservice "github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "user RPC stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	sqlx.DisableLog()
	config, err := rpcconfig.Load()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("user-rpc")
	if err != nil {
		return err
	}
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("user RPC Redis dependency initialization failed")
	}
	conn := sqlx.NewMysql(config.MySQLDSN)
	db, err := conn.RawDB()
	if err != nil {
		return errors.New("user RPC MySQL dependency initialization failed")
	}
	if err = db.PingContext(checkCtx); err != nil {
		return errors.New("user RPC MySQL dependency initialization failed")
	}
	store, err := social.NewSocialStore(conn)
	if err != nil {
		return err
	}
	generator, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	cache, err := social.NewRedisFriendStatusCache(redisClient, config.RedisNamespace)
	if err != nil {
		return err
	}
	socialService, err := social.NewService(store, generator, cache)
	if err != nil {
		return err
	}
	identities, err := message.NewSQLMessageStore(conn)
	if err != nil {
		return err
	}
	signer, err := auth.NewIdentitySigner(os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), time.Minute)
	if err != nil {
		return err
	}
	server, err := userrpc.NewServer(socialService, userrpc.MessageIdentityReservation{Store: identities, Signer: signer, Metrics: metric})
	if err != nil {
		return err
	}
	maintenanceCtx, cancelMaintenance := context.WithCancel(ctx)
	maintenanceConfig := message.IdentityMaintenanceConfig{Interval: config.IdentityCleanupInterval, StatsInterval: config.IdentityStatsInterval, Budget: config.IdentityCleanupBudget, BatchSize: config.IdentityCleanupBatch, MaxBatches: config.IdentityCleanupBatches}
	if err = maintenanceConfig.Validate(); err != nil {
		cancelMaintenance()
		return err
	}
	maintenanceDone := make(chan struct{})
	go func() {
		defer close(maintenanceDone)
		identities.MaintainIdentities(maintenanceCtx, metric, maintenanceConfig)
	}()
	defer func() { cancelMaintenance(); <-maintenanceDone }()
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/rpc/user", AdvertiseAddr: config.AdvertiseAddr, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	rpcServer, err := zrpc.NewServer(zrpc.RpcServerConf{ServiceConf: coreservice.ServiceConf{Name: "relayim-user-rpc"}, ListenOn: config.ListenAddr, Health: true, Timeout: 5000}, func(grpcServer *grpc.Server) {
		pb.RegisterUserRpcServer(grpcServer, server)
	})
	if err != nil {
		return err
	}
	rpcServer.AddUnaryInterceptors(signer.UnaryServiceServer(userrpc.AllowServiceRPC), metric.UnaryServerInterceptor)
	metricsListener, err := net.Listen("tcp", config.MetricsAddr)
	if err != nil {
		return fmt.Errorf("user RPC metrics listener initialization failed: %w", err)
	}
	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", metric.Handler())
	metricsMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	metricsServer := &http.Server{Handler: metric.HTTPMiddleware(metricsMux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	metricsErr := make(chan error, 1)
	go func() {
		if serveErr := metricsServer.Serve(metricsListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			metricsErr <- fmt.Errorf("user RPC metrics server stopped: %w", serveErr)
			proc.Shutdown()
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), config.ShutdownTimeout)
		defer cancel()
		_ = metricsServer.Shutdown(shutdownCtx)
	}()
	proc.SetTimeToForceQuit(config.ShutdownTimeout)
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			proc.Shutdown()
		case <-done:
		}
	}()
	defer close(done)
	logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword}}).Info(ctx, "RelayIM User RPC started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	rpcServer.Start()
	select {
	case err = <-metricsErr:
		return err
	default:
		return nil
	}
}
