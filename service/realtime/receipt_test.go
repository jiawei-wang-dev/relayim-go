package realtime

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/event"
)

type capturedReceiptPublisher struct {
	mu       sync.Mutex
	delivery []event.DeliveryAckPayload
	read     []event.ReadAckPayload
	err      error
}

func (p *capturedReceiptPublisher) PublishDelivery(_ context.Context, value event.DeliveryAckPayload) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.delivery = append(p.delivery, value)
	return p.err
}
func (p *capturedReceiptPublisher) PublishRead(_ context.Context, value event.ReadAckPayload) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.read = append(p.read, value)
	return p.err
}

func TestReceiptHandlerUsesAuthenticatedConnectionIdentity(t *testing.T) {
	publisher := &capturedReceiptPublisher{}
	handler, _ := NewReceiptHandler(publisher)
	handler.now = func() time.Time { return time.Date(2026, 8, 18, 1, 2, 3, 0, time.UTC) }
	connection := &Connection{userID: 77}

	response := handler.Handle(context.Background(), connection, []byte(`{"type":"deliver_ack","messageId":100,"sessionId":200}`))
	if len(publisher.delivery) != 1 || publisher.delivery[0].ReceiverUserID != 77 {
		t.Fatalf("trusted delivery identity was not derived from connection: %#v", publisher.delivery)
	}
	var outbound Outbound
	if err := json.Unmarshal(response, &outbound); err != nil || !outbound.Success || outbound.Type != "deliver_ack_ack" {
		t.Fatalf("delivery response=%s err=%v", response, err)
	}

	response = handler.Handle(context.Background(), connection, []byte(`{"type":"read_ack","messageId":101,"sessionId":200,"userId":999}`))
	if len(publisher.read) != 0 || string(response) != `{"type":"error","success":false,"code":"INVALID_ACK"}` {
		t.Fatalf("client identity field was accepted: response=%s read=%#v", response, publisher.read)
	}
}

type countingFrameHandler struct{ calls int }

func (h *countingFrameHandler) Handle(context.Context, *Connection, []byte) []byte {
	h.calls++
	return []byte(`{"ok":true}`)
}

func TestFrameDispatcherPreservesNumericChatFramesAndSeparatesReceipts(t *testing.T) {
	messages := &countingFrameHandler{}
	receipts := &countingFrameHandler{}
	dispatcher, _ := NewFrameDispatcher(messages, receipts)
	connection := &Connection{userID: 7}
	dispatcher.Handle(context.Background(), connection, []byte(`{"sessionId":1,"type":1,"content":"hello"}`))
	dispatcher.Handle(context.Background(), connection, []byte(`{"type":"read_ack","sessionId":1,"messageId":2}`))
	if messages.calls != 1 || receipts.calls != 1 {
		t.Fatalf("message calls=%d receipt calls=%d", messages.calls, receipts.calls)
	}
}

func TestRealtimeDeliveryValidationAcceptsReceiptNotifications(t *testing.T) {
	now := time.Now().UTC()
	delivery, _ := event.EncodeDeliveryAckNotification(10, 20, now)
	read, _ := event.EncodeReadAckNotification(20, 11, 30, now)
	result, _ := event.EncodeAckResultNotification("read_ack", false, "READ_ACK_FORBIDDEN", 20, 11)
	if err := event.ValidateRealtimeDelivery(delivery, 10); err != nil {
		t.Fatal(err)
	}
	if err := event.ValidateRealtimeDelivery(read, 11); err != nil {
		t.Fatal(err)
	}
	if err := event.ValidateRealtimeDelivery(read, 12); err == nil {
		t.Fatal("receipt messageId mismatch was accepted")
	}
	if err := event.ValidateRealtimeDelivery(result, 11); err != nil {
		t.Fatal(err)
	}
}
