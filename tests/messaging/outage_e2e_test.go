package messaging_test

import (
	"os"
	"testing"
	"time"
)

func TestPhase9KafkaOutageDoesNotReturnFalseSuccess(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE9_KAFKA_OUTAGE") == "" {
		t.Skip("phase-9 Kafka outage environment is not set")
	}
	connection := dial(t, os.Getenv("RELAYIM_TEST_WS_A"), os.Getenv("RELAYIM_TEST_TOKEN_A"))
	defer connection.Close()
	response := sendRaw(t, connection, map[string]any{
		"clientMessageId": "phase9-kafka-outage-" + time.Now().UTC().Format("150405.000000000"),
		"receiverId":      requiredInt64(t, "RELAYIM_TEST_USER_B"),
		"sessionId":       requiredInt64(t, "RELAYIM_TEST_SINGLE_SESSION"),
		"sessionType":     0,
		"type":            1,
		"content":         "must-not-be-accepted",
	})
	if response.Success || response.Code != "PUBLISHER_UNAVAILABLE" {
		t.Fatalf("Kafka outage returned false success: %#v", response)
	}
}
