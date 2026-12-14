package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/common/wireid"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
)

var ErrPublisherUnavailable = errors.New("message publisher is unavailable until phase 6")

const (
	SessionSingle int32 = 0
	SessionGroup  int32 = 1
)

type MessageIDGenerator interface{ NextID() int64 }
type MessagePublisher interface {
	Publish(context.Context, CanonicalMessage) (CanonicalMessage, bool, error)
}
type MessageValidator interface {
	ValidateSingle(context.Context, int64, int64, int64) (bool, string, error)
	ValidateGroup(context.Context, int64, int64) (bool, string, error)
}

type UnavailablePublisher struct{}

func (UnavailablePublisher) Publish(context.Context, CanonicalMessage) (CanonicalMessage, bool, error) {
	return CanonicalMessage{}, false, ErrPublisherUnavailable
}

type CanonicalMessage = event.MessagePayload

var ErrInvalidReplyTarget = errors.New("invalid reply target")

type inboundMessage struct {
	ClientMessageID string    `json:"clientMessageId"`
	SenderID        wireid.ID `json:"senderId"`
	ReceiverID      wireid.ID `json:"receiverId"`
	SessionID       wireid.ID `json:"sessionId"`
	SessionType     int32     `json:"sessionType"`
	Type            int32     `json:"type"`
	Content         string    `json:"content"`
	ReplyMessageID  wireid.ID `json:"replyMessageId"`
}

type MessageHandler struct {
	validator      MessageValidator
	publisher      MessagePublisher
	ids            MessageIDGenerator
	rpcTimeout     time.Duration
	now            func() time.Time
	legacySequence atomic.Uint64
	metrics        *relaymetrics.Metrics
}

func NewMessageHandler(validator MessageValidator, publisher MessagePublisher, ids MessageIDGenerator, rpcTimeout time.Duration, metric ...*relaymetrics.Metrics) (*MessageHandler, error) {
	if validator == nil || publisher == nil || ids == nil || rpcTimeout <= 0 {
		return nil, errors.New("message handler dependencies are required")
	}
	h := &MessageHandler{validator: validator, publisher: publisher, ids: ids, rpcTimeout: rpcTimeout, now: time.Now}
	if len(metric) > 0 {
		h.metrics = metric[0]
	}
	return h, nil
}

func (h *MessageHandler) Handle(ctx context.Context, connection *Connection, payload []byte) []byte {
	kind := "unknown"
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var inbound inboundMessage
	if err := decoder.Decode(&inbound); err != nil {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	if inbound.SessionID <= 0 || (inbound.SessionType != SessionSingle && inbound.SessionType != SessionGroup) || len(strings.TrimSpace(inbound.Content)) == 0 || len(inbound.Content) > chatmsg.MaxContent {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	if inbound.SessionType == SessionSingle {
		kind = "single"
	} else {
		kind = "group"
	}
	clientID := strings.TrimSpace(inbound.ClientMessageID)
	if inbound.ReplyMessageID < 0 {
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: "INVALID_REPLY_TARGET", ClientMessageID: clientID})
	}
	// Client commands are explicitly allowlisted. Reserved event types stay private.
	if inbound.Type == chatmsg.Rich || inbound.Type == chatmsg.Comment {
		if _, err := chatmsg.DecodeClient(inbound.Type, inbound.Content, inbound.SessionType == SessionGroup, connection.userID, int64(inbound.ReplyMessageID)); err != nil {
			return marshalOutbound(Outbound{Type: "ack", Success: false, Code: "INVALID_MESSAGE_DETAIL", ClientMessageID: clientID})
		}
	} else if inbound.Type != chatmsg.Text {
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: "UNSUPPORTED_MESSAGE_TYPE", ClientMessageID: clientID})
	}
	if clientID == "" {
		clientID = fmt.Sprintf("legacy:%s:%d", connection.connectionID, h.legacySequence.Add(1))
	}
	if len(clientID) > 64 {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_CLIENT_MESSAGE_ID"})
	}
	validationCtx, cancel := context.WithTimeout(ctx, h.rpcTimeout)
	allowed, reason, err := false, "", error(nil)
	receiverID, sessionID := int64(inbound.ReceiverID), int64(inbound.SessionID)
	if inbound.SessionType == SessionSingle {
		if receiverID <= 0 || receiverID == connection.userID {
			cancel()
			if h.metrics != nil {
				h.metrics.MessageReceived(kind, "failed")
			}
			return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_RECEIVER"})
		}
		allowed, reason, err = h.validator.ValidateSingle(validationCtx, connection.userID, receiverID, sessionID)
	} else {
		receiverID = 0
		allowed, reason, err = h.validator.ValidateGroup(validationCtx, connection.userID, sessionID)
	}
	cancel()
	if err != nil {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: "VALIDATION_UNAVAILABLE", ClientMessageID: clientID})
	}
	if !allowed {
		if h.metrics != nil {
			h.metrics.MessageReceived(kind, "failed")
		}
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: reason, ClientMessageID: clientID})
	}
	created := event.MessageTime(h.now())
	message := CanonicalMessage{MessageID: h.ids.NextID(), ClientMessageID: clientID, SenderID: connection.userID, ReceiverID: receiverID, SessionID: sessionID, SessionType: inbound.SessionType, MessageType: inbound.Type, Content: inbound.Content, ReplyMessageID: int64(inbound.ReplyMessageID), CreatedTime: created}
	ctx = auth.WithIdentity(ctx, auth.Identity{UserID: connection.userID, SessionID: connection.sessionID})
	publishCtx, publishCancel := context.WithTimeout(ctx, h.rpcTimeout)
	publishStart := time.Now()
	accepted, duplicate, err := h.publisher.Publish(publishCtx, message)
	publishCancel()
	if err != nil {
		if h.metrics != nil {
			h.metrics.ObservePublish("failed", time.Since(publishStart))
			h.metrics.MessageReceived(kind, "failed")
		}
		code := "PUBLISH_FAILED"
		if errors.Is(err, ErrPublisherUnavailable) {
			code = "PUBLISHER_UNAVAILABLE"
		} else if errors.Is(err, ErrPublishInProgress) {
			code = "DUPLICATE_IN_PROGRESS"
		} else if errors.Is(err, ErrClientIDConflict) {
			code = "CLIENT_MESSAGE_ID_CONFLICT"
		} else if errors.Is(err, chatmsg.ErrInvalid) {
			code = "INVALID_MESSAGE_DETAIL"
		} else if errors.Is(err, ErrInvalidReplyTarget) {
			code = "INVALID_REPLY_TARGET"
		}
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: code, ClientMessageID: clientID})
	}
	if h.metrics != nil {
		h.metrics.ObservePublish("success", time.Since(publishStart))
		h.metrics.MessageReceived(kind, "success")
	}
	code := ""
	if duplicate {
		code = "DUPLICATE"
	}
	return marshalOutbound(Outbound{Type: "ack", Success: true, Code: code, MessageID: accepted.MessageID, CreatedTime: accepted.CreatedTime.UTC().Format(time.RFC3339Nano), ClientMessageID: accepted.ClientMessageID})
}

type GRPCValidator struct{ client pb.UserRpcClient }

func NewGRPCValidator(client pb.UserRpcClient) (*GRPCValidator, error) {
	if client == nil {
		return nil, errors.New("User RPC client is required")
	}
	return &GRPCValidator{client: client}, nil
}
func (v *GRPCValidator) ValidateSingle(ctx context.Context, senderID, receiverID, sessionID int64) (bool, string, error) {
	response, err := v.client.ValidateSingleMessage(ctx, &pb.ValidateSingleMessageReq{SenderId: senderID, ReceiverId: receiverID, SessionId: sessionID})
	if err != nil {
		return false, "", err
	}
	return response.Allowed, response.RejectReason, nil
}
func (v *GRPCValidator) ValidateGroup(ctx context.Context, senderID, sessionID int64) (bool, string, error) {
	response, err := v.client.ValidateGroupMessage(ctx, &pb.ValidateGroupMessageReq{SenderId: senderID, SessionId: sessionID})
	if err != nil {
		return false, "", err
	}
	return response.Allowed, response.RejectReason, nil
}

func connectionID(nodeID string, id int64) string { return nodeID + "-" + strconv.FormatInt(id, 10) }
