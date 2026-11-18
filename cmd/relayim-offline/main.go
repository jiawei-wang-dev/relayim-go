package main

import (
	"context"
	"errors"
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
	"github.com/jiawei-wang-dev/relayim-go/common/restserver"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
	basemodel "github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/jiawei-wang-dev/relayim-go/service/offline"
	redis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "offline service stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	sqlx.DisableLog()
	config, err := offline.LoadConfig()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("offline")
	if err != nil {
		return err
	}
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword, config.IdentitySecret, config.Canal.Password, config.MySQLDSN}})
	checkCtx, cancelCheck := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCheck()
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("offline Redis dependency initialization failed")
	}
	conn := sqlx.NewMysql(config.MySQLDSN)
	repository, _ := offline.NewSQLRepository(conn)
	if err = repository.Ping(checkCtx); err != nil {
		return errors.New("offline MySQL dependency initialization failed")
	}
	if err = commonkafka.CheckTopic(checkCtx, config.KafkaBrokers, event.MessageTopic); err != nil {
		return errors.New("offline message Kafka dependency initialization failed")
	}
	if err = commonkafka.CheckTopic(checkCtx, config.KafkaBrokers, event.NotificationTopic); err != nil {
		return errors.New("offline notification Kafka dependency initialization failed")
	}
	publishers, err := commonkafka.NewPusherManager(commonkafka.Config{Brokers: config.KafkaBrokers, Topics: []string{event.NotificationTopic}})
	if err != nil {
		return errors.New("offline notification publisher initialization failed")
	}
	defer publishers.Close()
	cache, _ := offline.NewRedisHotCache(redisClient, config.RedisNamespace, config.HotCacheTTL)
	service, _ := offline.NewService(repository, cache, metric)
	signer, err := auth.NewIdentitySigner(config.IdentitySecret, time.Minute)
	if err != nil {
		return err
	}
	ids, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	baseStore, err := basemodel.NewStore(conn)
	if err != nil {
		return err
	}
	relaymetrics.RunSQLStateCollector(ctx, metric, conn, 15*time.Second, logger)
	dlq, err := message.NewSQLDeadLetterRecorder(baseStore, ids)
	if err != nil {
		return err
	}
	routeResolver, err := message.NewRedisRouteResolver(redisClient, config.RedisNamespace)
	if err != nil {
		return err
	}
	deliveryStream, err := message.NewRedisDeliveryStream(redisClient, config.RedisNamespace)
	if err != nil {
		return err
	}
	receiptStore, err := message.NewSQLReceiptStore(conn)
	if err != nil {
		return err
	}
	receiptHandler, err := message.NewReceiptHandler(receiptStore, routeResolver, deliveryStream, dlq)
	if err != nil {
		return err
	}
	messageStore, _ := message.NewSQLMessageStore(conn)
	messageHandler, _ := message.NewStoreHandlerWithReceipts(messageStore, receiptHandler, dlq, metric)
	messageReader := message.NewKafkaReader(config.KafkaBrokers, event.MessageTopic, event.StoreConsumerGroup, config.KafkaMaxBytes)
	messageConsumer, _ := offline.NewMessageStoreConsumer(messageReader, messageHandler, config.ConsumeMinBackoff, config.ConsumeMaxBackoff)
	messageConsumer.SetMetrics("message_store", metric)
	notificationHandler, _ := offline.NewNotificationStoreHandler(repository, dlq, metric)
	notificationHandler.EnableOnlineReminder(routeResolver, deliveryStream)
	notificationReader := message.NewKafkaReader(config.KafkaBrokers, event.NotificationTopic, event.NotificationStoreGroup, config.KafkaMaxBytes)
	notificationConsumer, _ := offline.NewNotificationStoreConsumer(notificationReader, notificationHandler, config.ConsumeMinBackoff, config.ConsumeMaxBackoff)
	notificationConsumer.SetMetrics("notification_store", metric)
	canalRecorder, _ := offline.NewSQLCanalErrorRecorder(conn, ids)
	canalRunner, err := offline.NewCanalRunner(config.Canal, offline.NewCanalFactory(config.Canal), cache, canalRecorder, metric)
	if err != nil {
		return err
	}
	outboxRunner, err := offline.NewNotificationOutboxRunner(repository, publishers, 200*time.Millisecond, metric)
	if err != nil {
		return err
	}
	ready := func() bool {
		return messageConsumer.Ready() && notificationConsumer.Ready() && canalRunner.Ready() && outboxRunner.Ready()
	}
	handler, _ := offline.NewHandler(service, signer, ready)
	server, err := restserver.New("relayim-offline", config.ListenAddr, 10*time.Second)
	if err != nil {
		return err
	}
	httpgen.Register(server.Server(), httpgen.ScopeOffline, handler)
	if err = server.EnableMetrics(metric); err != nil {
		return err
	}
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/services/offline-api", AdvertiseAddr: config.AdvertiseAddr, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	errorsChannel := make(chan error, 5)
	go func() { errorsChannel <- messageConsumer.Run(workerCtx) }()
	go func() { errorsChannel <- notificationConsumer.Run(workerCtx) }()
	go func() { errorsChannel <- canalRunner.Run(workerCtx) }()
	go func() { errorsChannel <- outboxRunner.Run(workerCtx) }()
	go func() { errorsChannel <- <-server.Start() }()
	logger.Info(ctx, "RelayIM Offline service started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	completed := 0
	var triggerErr error
	select {
	case <-ctx.Done():
	case err = <-errorsChannel:
		completed = 1
		if err != nil {
			triggerErr = err
		}
	case err = <-registrar.Errors():
		triggerErr = err
	}
	cancelWorkers()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancelShutdown()
	shutdownErr := server.Shutdown(shutdownCtx)
	consumerErr := errors.Join(messageConsumer.Close(), notificationConsumer.Close())
	runnerErr := triggerErr
	for completed < 5 {
		select {
		case stopped := <-errorsChannel:
			completed++
			if stopped != nil {
				runnerErr = errors.Join(runnerErr, stopped)
			}
		case <-shutdownCtx.Done():
			return errors.Join(shutdownErr, consumerErr, runnerErr, errors.New("offline components shutdown timed out"))
		}
	}
	return errors.Join(shutdownErr, consumerErr, runnerErr)
}
