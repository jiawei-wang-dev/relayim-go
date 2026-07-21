package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
	"github.com/jiawei-wang-dev/relayim-go/common/idgen"
	commonkafka "github.com/jiawei-wang-dev/relayim-go/common/kafka"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
	basemodel "github.com/jiawei-wang-dev/relayim-go/service/model"
	"github.com/jiawei-wang-dev/relayim-go/service/offline"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	redis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "message worker stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// Message content is a SQL parameter; suppress go-zero's expanded statement
	// logging so canonical payloads never enter application logs.
	sqlx.DisableLog()
	config, err := message.LoadConfig()
	if err != nil {
		return err
	}
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.RedisPassword}})
	checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
	defer checkCancel()
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("message worker Redis dependency initialization failed")
	}
	mysqlConn := sqlx.NewMysql(config.MySQLDSN)
	messageStore, err := message.NewSQLMessageStore(mysqlConn)
	if err != nil {
		return err
	}
	if err = messageStore.Ping(checkCtx); err != nil {
		return errors.New("message worker MySQL dependency initialization failed")
	}
	if err = commonkafka.CheckTopic(checkCtx, config.KafkaBrokers, event.MessageTopic); err != nil {
		return errors.New("message worker Kafka dependency initialization failed")
	}
	rpcConnection, err := grpc.NewClient(config.UserRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return errors.New("message worker User RPC dependency initialization failed")
	}
	defer rpcConnection.Close()
	if _, err = grpc_health_v1.NewHealthClient(rpcConnection).Check(checkCtx, &grpc_health_v1.HealthCheckRequest{}); err != nil {
		return errors.New("message worker User RPC dependency initialization failed")
	}
	ids, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	baseStore, err := basemodel.NewStore(mysqlConn)
	if err != nil {
		return err
	}
	dlq, err := message.NewSQLDeadLetterRecorder(baseStore, ids)
	if err != nil {
		return err
	}
	storeHandler, err := message.NewStoreHandler(messageStore, dlq)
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
	members, err := message.NewRPCGroupMemberSource(pb.NewUserRpcClient(rpcConnection))
	if err != nil {
		return err
	}
	routeHandler, err := message.NewRouteHandler(routeResolver, members, deliveryStream, dlq, config.MaxGroupMembers)
	if err != nil {
		return err
	}
	storeReader := message.NewKafkaReader(config.KafkaBrokers, event.MessageTopic, event.StoreConsumerGroup, config.KafkaMaxBytes)
	routeReader := message.NewKafkaReader(config.KafkaBrokers, event.MessageTopic, event.RouteConsumerGroup, config.KafkaMaxBytes)
	storeConsumer, _ := offline.NewMessageStoreConsumer(storeReader, storeHandler, config.ConsumeMinBackoff, config.ConsumeMaxBackoff)
	routeConsumer, _ := message.NewConsumer(routeReader, routeHandler, config.ConsumeMinBackoff, config.ConsumeMaxBackoff)
	workerCtx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	errorsChannel := make(chan error, 2)
	go func() { errorsChannel <- storeConsumer.Run(workerCtx) }()
	go func() { errorsChannel <- routeConsumer.Run(workerCtx) }()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /readyz", func(writer http.ResponseWriter, _ *http.Request) {
		if !storeConsumer.Ready() || !routeConsumer.Ready() {
			writer.WriteHeader(http.StatusServiceUnavailable)
			_, _ = writer.Write([]byte(`{"status":"not_ready"}`))
			return
		}
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte(`{"status":"ready"}`))
	})
	httpServer := &http.Server{Addr: config.ListenAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	httpErrors := make(chan error, 1)
	go func() { httpErrors <- httpServer.ListenAndServe() }()
	logger.Info(ctx, "RelayIM message worker started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	select {
	case <-ctx.Done():
	case err = <-errorsChannel:
		if err != nil {
			cancelWorker()
			return err
		}
	case err = <-httpErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			cancelWorker()
			return err
		}
	}
	cancelWorker()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer shutdownCancel()
	if err = httpServer.Shutdown(shutdownCtx); err != nil {
		return err
	}
	for completed := 0; completed < 2; completed++ {
		select {
		case err = <-errorsChannel:
			if err != nil {
				return err
			}
		case <-shutdownCtx.Done():
			_ = storeConsumer.Close()
			_ = routeConsumer.Close()
			return errors.New("message consumers shutdown timed out")
		}
	}
	return errors.Join(storeConsumer.Close(), routeConsumer.Close())
}
