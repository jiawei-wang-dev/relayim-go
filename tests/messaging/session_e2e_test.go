package messaging_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestPhase9LogoutRejectsEstablishedSocket(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_PHASE9_SESSION_REVOCATION") == "" {
		t.Skip("session-revocation integration environment is not set")
	}
	connection := dial(t, os.Getenv("RELAYIM_TEST_WS_A"), os.Getenv("RELAYIM_TEST_TOKEN_A"))
	defer connection.Close()
	request, err := http.NewRequest(http.MethodPost, os.Getenv("RELAYIM_TEST_GATEWAY_URL")+"/api/user/logout", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+os.Getenv("RELAYIM_TEST_TOKEN_A"))
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("logout status=%d", response.StatusCode)
	}
	_ = connection.WriteJSON(map[string]any{"clientMessageId": "after-logout-rejected", "receiverId": requiredInt64(t, "RELAYIM_TEST_USER_B"), "sessionId": requiredInt64(t, "RELAYIM_TEST_SINGLE_SESSION"), "sessionType": 0, "type": 1, "content": "must not publish after logout"})
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err = connection.ReadMessage()
	if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("established socket did not reject revoked identity: %v", err)
	}
	waitOfflineRoute(t, requiredInt64(t, "RELAYIM_TEST_USER_A"))
}
