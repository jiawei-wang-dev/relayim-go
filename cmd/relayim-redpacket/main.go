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
	"github.com/jiawei-wang-dev/relayim-go/service/redpacket"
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
		logsafe.New(os.Stderr, logsafe.Options{}).Error(context.Background(), "red packet service stopped", logsafe.Field{Key: "error_type", Value: logsafe.SafeErrorType(err)})
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	sqlx.DisableLog()
	config, err := redpacket.LoadConfig()
	if err != nil {
		return err
	}
	metric, err := relaymetrics.NewRegistry("redpacket")
	if err != nil {
		return err
	}
	logger := logsafe.New(os.Stdout, logsafe.Options{Secrets: []string{config.MySQLDSN, config.RedisPassword, config.IdentitySecret}})
	checkCtx, cancelCheck := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCheck()
	redisClient := redis.NewUniversalClient(&redis.UniversalOptions{Addrs: []string{config.RedisAddr}, Password: config.RedisPassword, DB: config.RedisDB})
	defer redisClient.Close()
	if err = redisClient.Ping(checkCtx).Err(); err != nil {
		return errors.New("red packet Redis dependency initialization failed")
	}
	conn := sqlx.NewMysql(config.MySQLDSN)
	ids, err := idgen.New(config.Snowflake)
	if err != nil {
		return err
	}
	store, err := redpacket.NewStore(conn, ids)
	if err != nil {
		return err
	}
	if err = store.Ping(checkCtx); err != nil {
		return errors.New("red packet MySQL dependency initialization failed")
	}
	for _, topic := range []string{event.MessageTopic, event.RedPacketClaimedTopic} {
		if err = commonkafka.CheckTopic(checkCtx, config.KafkaBrokers, topic); err != nil {
			return errors.New("red packet Kafka dependency initialization failed")
		}
	}
	publishers, err := commonkafka.NewPusherManager(commonkafka.Config{Brokers: config.KafkaBrokers, Topics: []string{event.MessageTopic, event.RedPacketClaimedTopic}})
	if err != nil {
		return err
	}
	defer publishers.Close()
	signer, err := auth.NewIdentitySigner(config.IdentitySecret, time.Minute)
	if err != nil {
		return err
	}
	rpcConnection, err := grpc.NewClient(config.UserRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(signer.UnaryServiceClient("redpacket")))
	if err != nil {
		return errors.New("red packet User RPC dependency initialization failed")
	}
	defer rpcConnection.Close()
	if _, err = grpc_health_v1.NewHealthClient(rpcConnection).Check(checkCtx, &grpc_health_v1.HealthCheckRequest{}); err != nil {
		return errors.New("red packet User RPC dependency initialization failed")
	}
	profiles, err := redpacket.NewRPCProfileSource(pb.NewUserRpcClient(rpcConnection))
	if err != nil {
		return err
	}
	keys, err := redpacket.NewKeyBuilder(config.RedisNamespace)
	if err != nil {
		return err
	}
	state, err := redpacket.NewRedisState(redisClient, keys, config.StateTTL, config.ClaimRetention)
	if err != nil {
		return err
	}
	service, err := redpacket.NewService(store, state, profiles, ids, config.ValidFor, redpacket.NewRandom(time.Now().UnixNano()), metric)
	if err != nil {
		return err
	}
	baseStore, err := basemodel.NewStore(conn)
	if err != nil {
		return err
	}
	dlq, err := message.NewSQLDeadLetterRecorder(baseStore, ids)
	if err != nil {
		return err
	}
	settlementHandler, err := redpacket.NewSettlementHandler(store, state, dlq, metric)
	if err != nil {
		return err
	}
	settlementReader := message.NewKafkaReader(config.KafkaBrokers, event.RedPacketClaimedTopic, event.RedPacketSettlementGroup, config.KafkaMaxBytes)
	settlementConsumer, err := message.NewConsumer(settlementReader, settlementHandler, 100*time.Millisecond, 5*time.Second)
	if err != nil {
		return err
	}
	settlementConsumer.SetMetrics("redpacket_settlement", metric)
	outboxRunner, err := redpacket.NewOutboxRunner(store, state, publishers, config.NodeID, config.RunnerInterval, config.OutboxClaimTTL, config.MaxRetries, metric)
	if err != nil {
		return err
	}
	relay, err := redpacket.NewClaimRelay(redisClient, keys, publishers, store, redpacket.ClaimRelayConfig{ConsumerName: config.NodeID, ReadBlock: config.ReadBlock, ClaimIdle: config.ClaimIdle, BatchSize: config.BatchSize, MaxDeliveries: config.RelayMaxDeliveries}, metric)
	if err != nil {
		return err
	}
	relaymetrics.RunStreamPendingCollector(ctx, metric, redisClient, []relaymetrics.StreamGroup{{Stream: keys.ReceiveStream(), Group: redpacket.ClaimRelayGroup}}, 15*time.Second, logger)
	claimReplayer, err := redpacket.NewClaimFailureReplayer(store, publishers, config.NodeID, config.RunnerInterval, config.OutboxClaimTTL, int(config.BatchSize), metric)
	if err != nil {
		return err
	}
	lock, err := redpacket.NewRedisLock(redisClient, keys.Lock(), config.NodeID, config.ExpirationLockTTL)
	if err != nil {
		return err
	}
	expiration, err := redpacket.NewExpirationRunner(store, state, lock, redpacket.ExpirationConfig{Interval: config.ExpirationInterval, LockTTL: config.ExpirationLockTTL, ProcessingTimeout: config.ProcessingTimeout, BatchSize: int(config.BatchSize)}, metric)
	if err != nil {
		return err
	}
	ready := func() bool {
		return outboxRunner.Ready() && relay.Ready() && claimReplayer.Ready() && settlementConsumer.Ready() && expiration.Ready()
	}
	handler, err := redpacket.NewHandler(service, signer, ready)
	if err != nil {
		return err
	}
	server, err := restserver.New("relayim-redpacket", config.ListenAddr, 10*time.Second)
	if err != nil {
		return err
	}
	httpgen.Register(server.Server(), httpgen.ScopeRedPacket, handler)
	if err = server.EnableMetrics(metric); err != nil {
		return err
	}
	registrar, err := register.RegisterService(ctx, register.RegisterOptions{Endpoints: config.EtcdEndpoints, ServiceKey: "/relayim/services/redpacket-api", AdvertiseAddr: config.AdvertiseAddr, LeaseTTL: 10 * time.Second, DialTimeout: 5 * time.Second, ShutdownTimeout: config.ShutdownTimeout})
	if err != nil {
		return err
	}
	defer registrar.Close()
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	errorsChannel := make(chan error, 6)
	go func() { errorsChannel <- outboxRunner.Run(workerCtx) }()
	go func() { errorsChannel <- relay.Run(workerCtx) }()
	go func() { errorsChannel <- claimReplayer.Run(workerCtx) }()
	go func() { errorsChannel <- settlementConsumer.Run(workerCtx) }()
	go func() { errorsChannel <- expiration.Run(workerCtx) }()
	go func() { errorsChannel <- <-server.Start() }()
	logger.Info(ctx, "RelayIM RedPacket service started", logsafe.Field{Key: "address", Value: config.ListenAddr})
	completed := 0
	var triggerErr error
	select {
	case <-ctx.Done():
	case stopped := <-errorsChannel:
		completed = 1
		if stopped != nil {
			triggerErr = stopped
		}
	case triggerErr = <-registrar.Errors():
	}
	cancelWorkers()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
	defer cancelShutdown()
	serverErr := server.Shutdown(shutdownCtx)
	consumerErr := settlementConsumer.Close()
	for completed < 6 {
		select {
		case stopped := <-errorsChannel:
			completed++
			if stopped != nil {
				triggerErr = errors.Join(triggerErr, stopped)
			}
		case <-shutdownCtx.Done():
			return errors.Join(triggerErr, serverErr, consumerErr, errors.New("red packet components shutdown timed out"))
		}
	}
	return errors.Join(triggerErr, serverErr, consumerErr)
}
