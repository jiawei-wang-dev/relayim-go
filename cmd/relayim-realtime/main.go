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
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	commonkafka "github.com/jiawei-wang-dev/relayim-go/common/kafka"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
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

func run(ctx context.Context) (runErr error) {
	config, err := realtime.LoadConfig()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("realtime")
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
	signer, err := auth.NewIdentitySigner(os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), time.Minute)
	if err != nil {
		return err
	}
	rpcConn, err := grpc.NewClient(config.UserRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(signer.UnaryServiceClient("realtime")))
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
	kafkaCheckCtx, kafkaCheckCancel := context.WithTimeout(ctx, 5*time.Second)
	err = commonkafka.CheckTopic(kafkaCheckCtx, config.KafkaBrokers, event.MessageTopic)
	kafkaCheckCancel()
	if err != nil {
		return errors.New("Kafka message-topic dependency initialization failed")
	}
	pushers, err := commonkafka.NewPusherManager(commonkafka.Config{Brokers: config.KafkaBrokers, Topics: []string{event.MessageTopic}})
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, pushers.Close()) }()
	userClient := pb.NewUserRpcClient(rpcConn)
	validator, err := realtime.NewGRPCValidator(userClient)
	if err != nil {
		return err
	}
	publisher, err := realtime.NewKafkaMessagePublisher(redisClient, pushers, generator, config.RedisNamespace, config.NodeID, config.PublishTimeout, config.MessageDedupeTTL, config.PublishLockTTL, realtime.RPCMessageIdentityStore{Client: userClient, Signer: signer})
	if err != nil {
		return err
	}
	messageHandler, err := realtime.NewMessageHandler(validator, publisher, generator, config.RPCTimeout, metric)
	if err != nil {
		return err
	}
	receiptPublisher, err := realtime.NewKafkaReceiptPublisher(pushers, generator, config.PublishTimeout)
	if err != nil {
		return err
	}
	receiptHandler, err := realtime.NewReceiptHandler(receiptPublisher)
	if err != nil {
		return err
	}
	frameDispatcher, err := realtime.NewFrameDispatcher(messageHandler, receiptHandler)
	if err != nil {
		return err
	}
	manager := realtime.NewChannelManager(metric)
	limitedFrames, err := realtime.NewLimitedFrames(redisClient, frameDispatcher, config.RedisNamespace, config.MessageRate, config.ReceiptRate, config.RPCTimeout)
	if err != nil {
		return err
	}
	deliveryConsumer, err := realtime.NewDeliveryConsumer(redisClient, manager, realtime.DeliveryConsumerConfig{Namespace: config.RedisNamespace, NodeID: config.NodeID, ConsumerName: config.DeliveryConsumerName, ReadBlock: config.DeliveryReadBlock, ClaimIdle: config.DeliveryClaimIdle, BatchSize: config.DeliveryBatchSize, MaxDeliveries: config.DeliveryMaxAttempts}, metric)
	if err != nil {
		return err
	}
	relaymetrics.RunStreamPendingCollector(ctx, metric, redisClient, []relaymetrics.StreamGroup{{Stream: deliveryConsumer.StreamName(), Group: realtime.DeliveryConsumerGroup}}, 15*time.Second, logger)
	initializeCtx, initializeCancel := context.WithTimeout(ctx, 5*time.Second)
	err = deliveryConsumer.Initialize(initializeCtx)
	initializeCancel()
	if err != nil {
		return err
	}
	realtimeServer, err := realtime.NewServer(config, authenticator, manager, routes, limitedFrames, generator, metric)
	if err != nil {
		return err
	}
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/services/realtime/" + config.NodeID, AdvertiseAddr: config.AdvertiseAddr, RegistrationValue: config.PublicWSURL, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	serviceCtx, cancelService := context.WithCancel(ctx)
	defer cancelService()
	deliveryErrors := make(chan error, 1)
	go func() { deliveryErrors <- deliveryConsumer.Run(serviceCtx) }()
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
	case err = <-deliveryErrors:
		realtimeServer.SetReady(false)
		if err != nil {
			return err
		}
	}
	realtimeServer.SetReady(false)
	cancelService()
	realtimeServer.Shutdown()
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancel()
	if err = httpServer.Shutdown(shutdownCtx); err != nil {
		return err
	}
	select {
	case err = <-deliveryErrors:
		return err
	case <-shutdownCtx.Done():
		return errors.New("Realtime delivery consumer shutdown timed out")
	}
}
