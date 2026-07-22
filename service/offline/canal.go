package offline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/withlin/canal-go/client"
	protocol "github.com/withlin/canal-go/protocol"
	entry "github.com/withlin/canal-go/protocol/entry"
	"google.golang.org/protobuf/proto"

	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

type CanalConnector interface {
	Connect() error
	Subscribe(string) error
	GetWithOutAck(int32, *int64, *int32) (*protocol.Message, error)
	Ack(int64) error
	RollBack(int64) error
	DisConnection() error
}
type CanalFactory func() CanalConnector

type CanalConfig struct {
	Address, Username, Password, Destination, Schema, Table string
	Port                                                    int
	SocketTimeout, IdleTimeout, MinBackoff, MaxBackoff      time.Duration
	BatchSize                                               int32
}

func (c CanalConfig) Validate() error {
	if c.Address == "" || c.Port < 1 || c.Port > 65535 || c.Destination == "" || c.Schema == "" || c.Table == "" || c.SocketTimeout <= 0 || c.IdleTimeout <= 0 || c.MinBackoff <= 0 || c.MaxBackoff < c.MinBackoff || c.BatchSize < 1 {
		return errors.New("invalid Canal configuration")
	}
	return nil
}
func NewCanalFactory(config CanalConfig) CanalFactory {
	return func() CanalConnector {
		return client.NewSimpleCanalConnector(config.Address, config.Port, config.Username, config.Password, config.Destination, int32(config.SocketTimeout/time.Millisecond), int32(config.IdleTimeout/time.Millisecond))
	}
}

type PermanentCanalErrorRecorder interface {
	RecordCanalError(context.Context, int64, string) error
}
type CanalRunner struct {
	config    CanalConfig
	factory   CanalFactory
	cache     HotCache
	recorder  PermanentCanalErrorRecorder
	ready     atomic.Bool
	lagMillis atomic.Int64
	metrics   *relaymetrics.Metrics
}

func NewCanalRunner(config CanalConfig, factory CanalFactory, cache HotCache, recorder PermanentCanalErrorRecorder, metric ...*relaymetrics.Metrics) (*CanalRunner, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if factory == nil || cache == nil || recorder == nil {
		return nil, errors.New("Canal runner dependencies are required")
	}
	r := &CanalRunner{config: config, factory: factory, cache: cache, recorder: recorder}
	if len(metric) > 0 {
		r.metrics = metric[0]
	}
	return r, nil
}
func (r *CanalRunner) Ready() bool { return r.ready.Load() }
func (r *CanalRunner) Lag() time.Duration {
	return time.Duration(r.lagMillis.Load()) * time.Millisecond
}
func (r *CanalRunner) Run(ctx context.Context) error {
	backoff := r.config.MinBackoff
	for ctx.Err() == nil {
		connector := r.factory()
		err := r.consume(ctx, connector)
		_ = connector.DisConnection()
		r.ready.Store(false)
		if ctx.Err() != nil {
			return nil
		}
		if !wait(ctx, backoff) {
			return nil
		}
		backoff *= 2
		if backoff > r.config.MaxBackoff {
			backoff = r.config.MaxBackoff
		}
		if err == nil {
			backoff = r.config.MinBackoff
		}
	}
	return nil
}
func (r *CanalRunner) consume(ctx context.Context, connector CanalConnector) error {
	if err := connector.Connect(); err != nil {
		return fmt.Errorf("connect Canal: %w", err)
	}
	if err := connector.Subscribe(r.config.Schema + "\\." + r.config.Table); err != nil {
		return fmt.Errorf("subscribe Canal: %w", err)
	}
	r.ready.Store(true)
	timeout := int64(500)
	unit := int32(1)
	for ctx.Err() == nil {
		message, err := connector.GetWithOutAck(r.config.BatchSize, &timeout, &unit)
		if err != nil {
			return fmt.Errorf("fetch Canal batch: %w", err)
		}
		if message == nil || message.Id < 0 || len(message.Entries) == 0 {
			continue
		}
		batchErr := r.process(ctx, message)
		if batchErr != nil {
			if rollbackErr := connector.RollBack(message.Id); rollbackErr != nil {
				return errors.Join(batchErr, fmt.Errorf("rollback Canal batch: %w", rollbackErr))
			}
			return batchErr
		}
		if err = connector.Ack(message.Id); err != nil {
			return fmt.Errorf("ACK Canal batch: %w", err)
		}
	}
	return nil
}
func (r *CanalRunner) process(ctx context.Context, message *protocol.Message) error {
	for index := range message.Entries {
		item := &message.Entries[index]
		header := item.GetHeader()
		if item.GetEntryType() != entry.EntryType_ROWDATA || header.GetSchemaName() != r.config.Schema || header.GetTableName() != r.config.Table {
			continue
		}
		change := new(entry.RowChange)
		if err := proto.Unmarshal(item.GetStoreValue(), change); err != nil {
			if recordErr := r.recorder.RecordCanalError(ctx, message.Id, "invalid row change"); recordErr != nil {
				return recordErr
			}
			continue
		}
		if change.GetEventType() != entry.EventType_INSERT {
			continue
		}
		for _, row := range change.GetRowDatas() {
			parsed, err := messageFromColumns(row.GetAfterColumns())
			if err != nil {
				if r.metrics != nil {
					r.metrics.CanalEvent("message", "insert", "failed", time.Time{})
				}
				if recordErr := r.recorder.RecordCanalError(ctx, message.Id, "invalid message columns"); recordErr != nil {
					return recordErr
				}
				continue
			}
			if err = r.cache.Put(ctx, parsed); err != nil {
				if r.metrics != nil {
					r.metrics.CanalEvent("message", "insert", "failed", time.Time{})
				}
				return err
			}
			lag := time.Since(parsed.CreatedTime)
			if lag < 0 {
				lag = 0
			}
			r.lagMillis.Store(lag.Milliseconds())
			if r.metrics != nil {
				r.metrics.CanalEvent("message", "insert", "success", parsed.CreatedTime)
			}
		}
	}
	return nil
}

func messageFromColumns(columns []*entry.Column) (generated.Message, error) {
	values := make(map[string]string, len(columns))
	nulls := make(map[string]bool, len(columns))
	for _, column := range columns {
		values[column.GetName()] = column.GetValue()
		nulls[column.GetName()] = column.GetIsNull()
	}
	required := []string{"message_id", "sender_id", "session_id", "type", "content", "session_type", "created_time"}
	for _, name := range required {
		if _, ok := values[name]; !ok {
			return generated.Message{}, fmt.Errorf("missing %s", name)
		}
	}
	parse := func(name string) (int64, error) { return strconv.ParseInt(values[name], 10, 64) }
	id, e := parse("message_id")
	if e != nil {
		return generated.Message{}, e
	}
	sender, e := parse("sender_id")
	if e != nil {
		return generated.Message{}, e
	}
	session, e := parse("session_id")
	if e != nil {
		return generated.Message{}, e
	}
	kind, e := parse("type")
	if e != nil {
		return generated.Message{}, e
	}
	sessionType, e := parse("session_type")
	if e != nil {
		return generated.Message{}, e
	}
	created, e := time.Parse("2006-01-02 15:04:05.999", values["created_time"])
	if e != nil {
		created, e = time.Parse("2006-01-02 15:04:05", values["created_time"])
		if e != nil {
			return generated.Message{}, e
		}
	}
	result := generated.Message{MessageId: id, SenderId: sender, SessionId: session, Type: kind, Content: values["content"], SessionType: sessionType, CreatedTime: created.UTC()}
	if value := values["client_message_id"]; value != "" && !nulls["client_message_id"] {
		result.ClientMessageId = sql.NullString{String: value, Valid: true}
	}
	if value := values["reply_id"]; value != "" && !nulls["reply_id"] {
		reply, e := strconv.ParseInt(value, 10, 64)
		if e != nil {
			return generated.Message{}, e
		}
		result.ReplyId = sql.NullInt64{Int64: reply, Valid: true}
	}
	return result, nil
}
func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type SQLCanalErrorRecorder struct {
	conn interface {
		ExecCtx(context.Context, string, ...any) (sql.Result, error)
	}
	ids interface{ NextID() int64 }
}

func NewSQLCanalErrorRecorder(conn interface {
	ExecCtx(context.Context, string, ...any) (sql.Result, error)
}, ids interface{ NextID() int64 }) (*SQLCanalErrorRecorder, error) {
	if conn == nil || ids == nil {
		return nil, errors.New("Canal error recorder connection is required")
	}
	return &SQLCanalErrorRecorder{conn: conn, ids: ids}, nil
}
func (r *SQLCanalErrorRecorder) RecordCanalError(ctx context.Context, batchID int64, reason string) error {
	_, err := r.conn.ExecCtx(ctx, `INSERT INTO dead_letter_event(id,source,topic,consumer_group,event_id,event_type,event_version,payload_digest,error_code,error_message,retry_count,created_time) VALUES(?,?,?,?,?,?,?,?,?,?,0,UTC_TIMESTAMP(3))`, r.ids.NextID(), "canal", "mysql-binlog", "relayim-canal-hot-cache-v1", strconv.FormatInt(batchID, 10), "relayim.mysql.message.insert", 1, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", "INVALID_ROW", reason)
	return err
}
