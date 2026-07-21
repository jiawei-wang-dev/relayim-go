package offline

import (
	"testing"
	"time"
)

func TestMessageStoreConsumerRejectsMissingRuntimeDependencies(t *testing.T) {
	if _, err := NewMessageStoreConsumer(nil, nil, time.Millisecond, time.Second); err == nil {
		t.Fatal("missing Store consumer dependencies were accepted")
	}
}
