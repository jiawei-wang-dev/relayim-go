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

	"github.com/jiawei-wang-dev/relayim-go/common/event"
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

type inboundMessage struct {
	ClientMessageID string `json:"clientMessageId"`
	SenderID        int64  `json:"senderId"`
	ReceiverID      int64  `json:"receiverId"`
	SessionID       int64  `json:"sessionId"`
	SessionType     int32  `json:"sessionType"`
	Type            int32  `json:"type"`
	Content         string `json:"content"`
}

type MessageHandler struct {
	validator      MessageValidator
	publisher      MessagePublisher
	ids            MessageIDGenerator
	rpcTimeout     time.Duration
	now            func() time.Time
	legacySequence atomic.Uint64
}

func NewMessageHandler(validator MessageValidator, publisher MessagePublisher, ids MessageIDGenerator, rpcTimeout time.Duration) (*MessageHandler, error) {
	if validator == nil || publisher == nil || ids == nil || rpcTimeout <= 0 {
		return nil, errors.New("message handler dependencies are required")
	}
	return &MessageHandler{validator: validator, publisher: publisher, ids: ids, rpcTimeout: rpcTimeout, now: time.Now}, nil
}

func (h *MessageHandler) Handle(ctx context.Context, connection *Connection, payload []byte) []byte {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var inbound inboundMessage
	if err := decoder.Decode(&inbound); err != nil {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	if inbound.SessionID <= 0 || (inbound.SessionType != SessionSingle && inbound.SessionType != SessionGroup) || len(strings.TrimSpace(inbound.Content)) == 0 || len(inbound.Content) > 65536 {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_MESSAGE"})
	}
	clientID := strings.TrimSpace(inbound.ClientMessageID)
	if clientID == "" {
		clientID = fmt.Sprintf("legacy:%s:%d", connection.connectionID, h.legacySequence.Add(1))
	}
	if len(clientID) > 64 {
		return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_CLIENT_MESSAGE_ID"})
	}
	validationCtx, cancel := context.WithTimeout(ctx, h.rpcTimeout)
	allowed, reason, err := false, "", error(nil)
	if inbound.SessionType == SessionSingle {
		if inbound.ReceiverID <= 0 || inbound.ReceiverID == connection.userID {
			cancel()
			return marshalOutbound(Outbound{Type: "error", Success: false, Code: "INVALID_RECEIVER"})
		}
		allowed, reason, err = h.validator.ValidateSingle(validationCtx, connection.userID, inbound.ReceiverID, inbound.SessionID)
	} else {
		allowed, reason, err = h.validator.ValidateGroup(validationCtx, connection.userID, inbound.SessionID)
	}
	cancel()
	if err != nil {
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: "VALIDATION_UNAVAILABLE", ClientMessageID: clientID})
	}
	if !allowed {
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: reason, ClientMessageID: clientID})
	}
	created := h.now().UTC()
	message := CanonicalMessage{MessageID: h.ids.NextID(), ClientMessageID: clientID, SenderID: connection.userID, ReceiverID: inbound.ReceiverID, SessionID: inbound.SessionID, SessionType: inbound.SessionType, MessageType: inbound.Type, Content: inbound.Content, CreatedTime: created}
	publishCtx, publishCancel := context.WithTimeout(ctx, h.rpcTimeout)
	accepted, duplicate, err := h.publisher.Publish(publishCtx, message)
	publishCancel()
	if err != nil {
		code := "PUBLISH_FAILED"
		if errors.Is(err, ErrPublisherUnavailable) {
			code = "PUBLISHER_UNAVAILABLE"
		} else if errors.Is(err, ErrPublishInProgress) {
			code = "DUPLICATE_IN_PROGRESS"
		} else if errors.Is(err, ErrClientIDConflict) {
			code = "CLIENT_MESSAGE_ID_CONFLICT"
		}
		return marshalOutbound(Outbound{Type: "ack", Success: false, Code: code, ClientMessageID: clientID})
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
