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
	register "github.com/jiawei-wang-dev/relayim-go/common/etcd"
	"github.com/jiawei-wang-dev/relayim-go/common/health"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/restserver"
	"github.com/jiawei-wang-dev/relayim-go/common/verification"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen"
	userapi "github.com/jiawei-wang-dev/relayim-go/service/user/api"
	"github.com/jiawei-wang-dev/relayim-go/service/user/chat"
	userconfig "github.com/jiawei-wang-dev/relayim-go/service/user/config"
	"github.com/jiawei-wang-dev/relayim-go/service/user/model"
	userservice "github.com/jiawei-wang-dev/relayim-go/service/user/service"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	"github.com/jiawei-wang-dev/relayim-go/service/user/storage"
	redis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger := logsafe.New(os.Stderr, logsafe.Options{})
		logger.Error(context.Background(), "user API stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	sqlx.DisableLog()
	config, err := userconfig.Load()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("user-api")
	if err != nil {
		return err
	}
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword, config.JWT.SigningKey, config.IdentitySecret, config.MinIO.AccessKey, config.MinIO.SecretKey, config.Verification.HashPepper, config.VerificationWebhookToken}})
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("Redis dependency initialization failed")
	}
	keys, _ := auth.NewKeyBuilder(config.RedisNamespace)
	sessions, _ := auth.NewRedisStore(redisClient, keys)
	loginLimiter, _ := auth.NewRedisLoginLimiter(redisClient, keys, config.LoginFailureLimit, config.LoginFailureWindow)
	verificationKeys, _ := verification.NewRedisKeyBuilder(config.RedisNamespace)
	verificationStore, _ := verification.NewRedisStore(redisClient, verificationKeys)
	var sender verification.Sender
	if config.Environment == "test" {
		sender, err = verification.NewFileSender(config.VerificationDeliveryFile)
	} else {
		sender, err = verification.NewWebhookSender(config.VerificationWebhookURL, config.VerificationWebhookToken, 5*time.Second)
	}
	if err != nil {
		return err
	}
	verificationService, _ := verification.NewService(config.Verification, verificationStore, sender)
	tokenManager, _ := auth.NewManager(config.JWT)
	signer, _ := auth.NewIdentitySigner(config.IdentitySecret, time.Minute)
	generator, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	mysqlConn := sqlx.NewMysql(config.MySQLDSN)
	repository, err := model.NewStore(mysqlConn)
	if err != nil {
		return err
	}
	if err = repository.Ping(checkCtx); err != nil {
		return errors.New("MySQL dependency initialization failed")
	}
	minioClient, err := storage.NewMinIO(config.MinIO)
	if err != nil {
		return err
	}
	if err = minioClient.Ping(checkCtx); err != nil {
		return errors.New("MinIO dependency initialization failed")
	}
	if err = minioClient.EnsureBucket(checkCtx, config.MinIO.Bucket); err != nil {
		return errors.New("MinIO bucket initialization failed")
	}
	avatars, _ := storage.NewService(config.MinIO, minioClient)
	source, err := discovery.NewEtcdSource(config.EtcdEndpoints, 5*time.Second)
	if err != nil {
		return err
	}
	resolver, err := discovery.NewResolver(ctx, "/relayim/services/realtime", source)
	if err != nil {
		return err
	}
	defer resolver.Close()
	locator, _ := userservice.NewDiscoveryRealtimeLocator(resolver)
	service, err := userservice.New(userservice.Options{Repository: repository, Passwords: config.Password, Tokens: tokenManager, Sessions: sessions, Verification: verificationService, LoginLimiter: loginLimiter, IDs: generator, Avatars: avatars, Realtime: locator, AccessTTL: config.JWT.AccessTTL, RefreshTTL: config.JWT.RefreshTTL, SingleLogin: config.JWT.SingleLogin})
	if err != nil {
		return err
	}
	socialStore, err := social.NewSocialStore(mysqlConn)
	if err != nil {
		return err
	}
	friendCache, err := social.NewRedisFriendStatusCache(redisClient, config.RedisNamespace)
	if err != nil {
		return err
	}
	socialService, err := social.NewService(socialStore, generator, friendCache)
	if err != nil {
		return err
	}
	chatHandler, err := chat.New(mysqlConn, minioClient, config.MinIO.Bucket, logger)
	if err != nil {
		return err
	}
	handler, err := userapi.NewHandlerWithSocial(service, socialService, signer, chatHandler)
	if err != nil {
		return err
	}
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/services/user-api", AdvertiseAddr: config.AdvertiseAddr, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	server, err := restserver.New("relayim-user-api", config.ListenAddr, 10*time.Second)
	if err != nil {
		return err
	}
	httpgen.Register(server.Server(), httpgen.ScopeUser, health.GateReadiness(handler, map[string]health.Checker{
		"mysql": repository.Ping, "redis": sessions.Ping, "minio": minioClient.Ping,
	}, 2*time.Second))
	if err = server.EnableMetrics(metric); err != nil {
		return err
	}
	serveErrors := server.Start()
	logger.Info(ctx, "RelayIM User API started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	var triggerErr error
	select {
	case <-ctx.Done():
	case err = <-serveErrors:
		triggerErr = err
	case err = <-registrar.Errors():
		triggerErr = err
	}
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancelShutdown()
	return errors.Join(triggerErr, server.Shutdown(shutdownCtx))
}
