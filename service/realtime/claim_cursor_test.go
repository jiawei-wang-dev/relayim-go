package realtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	redis "github.com/redis/go-redis/v9"
)

type claimCursorHook struct {
	starts   []string
	finishAt int
}

func (h *claimCursorHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *claimCursorHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *claimCursorHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if command, ok := cmd.(*redis.XAutoClaimCmd); ok {
			h.starts = append(h.starts, fmt.Sprint(cmd.Args()[5]))
			cursor := fmt.Sprintf("%d-0", len(h.starts)+1)
			if len(h.starts) == h.finishAt {
				cursor = "0-0"
			}
			command.SetVal(nil, cursor)
			return nil
		}
		return next(ctx, cmd)
	}
}

func TestClaimCursorContinuesEmptyPagesAndResumesBudget(t *testing.T) {
	for _, finish := range []int{3, 0} {
		client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
		defer client.Close()
		hook := &claimCursorHook{finishAt: finish}
		client.AddHook(hook)
		consumer, _ := NewDeliveryConsumer(client, NewChannelManager(), DeliveryConsumerConfig{Namespace: "cursor", NodeID: "n", ConsumerName: "c", ReadBlock: time.Millisecond, ClaimIdle: time.Second, BatchSize: 1, MaxDeliveries: 3})
		if err := consumer.claimPending(context.Background()); err != nil {
			t.Fatal(err)
		}
		if finish == 3 {
			if len(hook.starts) != 3 || consumer.claimCursor != "0-0" {
				t.Fatalf("empty pages: %v cursor=%s", hook.starts, consumer.claimCursor)
			}
		} else {
			if len(hook.starts) != 32 {
				t.Fatalf("unbounded scan=%d", len(hook.starts))
			}
			saved := consumer.claimCursor
			if err := consumer.claimPending(context.Background()); err != nil {
				t.Fatal(err)
			}
			if hook.starts[32] != saved {
				t.Fatal("scan restarted instead of resuming")
			}
		}
	}
}

func TestMessageHandlerRejectsUnsupportedClientTypeBeforePublish(t *testing.T) {
	for _, kind := range []int{-1, 0, 3, 200, 2147483647} {
		publisher := &publisherStub{}
		handler, _ := NewMessageHandler(&validatorStub{allowed: true}, publisher, &sequenceIDs{}, time.Second)
		connection := testConnection(t, 42, "type", newFakeSocket(), &fakeRoutes{}, 1)
		response := handler.Handle(context.Background(), connection, []byte(fmt.Sprintf(`{"clientMessageId":"type-test","receiverId":43,"sessionId":50,"sessionType":0,"type":%d,"content":"valid text"}`, kind)))
		if publisher.message.MessageID != 0 || !containsUnsupported(response) {
			t.Fatalf("type=%d response=%s published=%+v", kind, response, publisher.message)
		}
	}
}

func containsUnsupported(payload []byte) bool {
	return string(payload) == `{"type":"ack","success":false,"code":"UNSUPPORTED_MESSAGE_TYPE","clientMessageId":"type-test"}`
}
