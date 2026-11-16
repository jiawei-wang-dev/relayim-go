package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
	redis "github.com/redis/go-redis/v9"
)

// A user-wide bucket survives reconnects and is shared across Realtime nodes.
// Chat and receipt budgets are independent so reading cannot starve sending.
type LimitedFrames struct {
	client                   redis.UniversalClient
	inner                    FrameHandler
	prefix                   string
	messageRate, receiptRate int
	timeout                  time.Duration
}

var frameLimitScript = redis.NewScript(`
local n=redis.call('INCR',KEYS[1])
if n==1 then redis.call('PEXPIRE',KEYS[1],1000) end
return n<=tonumber(ARGV[1]) and 1 or 0`)

func NewLimitedFrames(client redis.UniversalClient, inner FrameHandler, namespace string, messageRate, receiptRate int, timeout time.Duration) (*LimitedFrames, error) {
	if client == nil || inner == nil || namespace == "" || messageRate < 1 || messageRate > 1000 || receiptRate < 1 || receiptRate > 5000 || timeout <= 0 {
		return nil, errors.New("invalid realtime frame rate configuration")
	}
	return &LimitedFrames{client: client, inner: inner, prefix: namespace + ":frame-limit:", messageRate: messageRate, receiptRate: receiptRate, timeout: timeout}, nil
}

func (l *LimitedFrames) Handle(ctx context.Context, connection *Connection, payload []byte) []byte {
	var header struct {
		Type      json.RawMessage `json:"type"`
		ClientID  string          `json:"clientMessageId"`
		MessageID wireid.ID       `json:"messageId"`
		SessionID wireid.ID       `json:"sessionId"`
	}
	_ = json.Unmarshal(payload, &header)
	var kind string
	_ = json.Unmarshal(header.Type, &kind)
	bucket, maximum := "message", l.messageRate
	responseType := "error"
	if kind == "read_ack" || kind == "deliver_ack" {
		bucket, maximum, responseType = "receipt", l.receiptRate, kind+"_ack"
	}
	attempt, cancel := context.WithTimeout(ctx, l.timeout)
	allowed, err := frameLimitScript.Run(attempt, l.client, []string{l.prefix + strconv.FormatInt(connection.userID, 10) + ":" + bucket}, maximum).Int()
	cancel()
	if err != nil || allowed != 1 {
		code := "RATE_LIMITED"
		if err != nil {
			code = "DEPENDENCY_UNAVAILABLE"
		}
		return marshalOutbound(Outbound{Type: responseType, Success: false, Code: code, ClientMessageID: header.ClientID, MessageID: int64(header.MessageID), SessionID: int64(header.SessionID)})
	}
	return l.inner.Handle(ctx, connection, payload)
}
