package observability

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type smokeUser struct {
	ID      int64
	Token   string
	Account string
}

func TestObservabilityWebSocketAndMessageMetrics(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_OBSERVABILITY") != "1" {
		t.Skip("set RELAYIM_TEST_OBSERVABILITY=1 for the live Compose smoke test")
	}
	gateway := requiredEnv(t, "RELAYIM_TEST_GATEWAY_URL")
	prometheus := requiredEnv(t, "RELAYIM_TEST_PROMETHEUS_URL")
	verification := requiredEnv(t, "RELAYIM_TEST_VERIFICATION_FILE")
	origin := requiredEnv(t, "RELAYIM_TEST_WS_ORIGIN")
	baseline := queryValue(t, prometheus, "sum(relayim_websocket_connections)")
	messageBaseline := queryValue(t, prometheus, "sum(relayim_message_publish_total)")

	userA := registerUser(t, gateway, verification, "a")
	userB := registerUser(t, gateway, verification, "b")
	postJSON(t, gateway+"/api/contact/"+strconv.FormatInt(userA.ID, 10)+"/friend/"+strconv.FormatInt(userB.ID, 10), userA.Token, map[string]any{"msg": "observability smoke"}, nil)
	postJSON(t, gateway+"/api/contact/"+strconv.FormatInt(userB.ID, 10)+"/application/1", userB.Token, map[string]any{"receiveuserIds": []string{strconv.FormatInt(userA.ID, 10)}}, nil)
	var friend struct {
		Data struct {
			SessionID string `json:"sessionId"`
		} `json:"data"`
	}
	getJSON(t, gateway+"/api/contact/"+strconv.FormatInt(userA.ID, 10)+"/friend/"+strconv.FormatInt(userB.ID, 10), userA.Token, &friend)
	sessionID, err := strconv.ParseInt(friend.Data.SessionID, 10, 64)
	if err != nil || sessionID <= 0 {
		t.Fatal("friendship did not return a session ID")
	}

	wsA := dialWebSocket(t, requiredEnv(t, "RELAYIM_TEST_WS_A"), origin, userA.Token)
	defer wsA.Close()
	wsB := dialWebSocket(t, requiredEnv(t, "RELAYIM_TEST_WS_B"), origin, userB.Token)
	defer wsB.Close()
	waitValue(t, prometheus, "sum(relayim_websocket_connections)", func(value float64) bool { return value >= baseline+2 })

	clientID := fmt.Sprintf("observability-%d", time.Now().UnixNano())
	payload := map[string]any{"clientMessageId": clientID, "receiverId": userB.ID, "sessionId": sessionID, "sessionType": 0, "type": 1, "content": "RelayIM observability smoke"}
	if err := wsA.WriteJSON(payload); err != nil {
		t.Fatalf("send WebSocket message: %v", err)
	}
	_ = wsA.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, ack, err := wsA.ReadMessage()
	if err != nil || !bytes.Contains(ack, []byte(`"success":true`)) {
		t.Fatalf("message ACK: %s err=%v", ack, err)
	}
	_ = wsB.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, _, err = wsB.ReadMessage(); err != nil {
		t.Fatalf("receive routed WebSocket message: %v", err)
	}
	waitValue(t, prometheus, "sum(relayim_message_publish_total)", func(value float64) bool { return value > messageBaseline })
	for _, query := range []string{"sum(relayim_message_received_total)", "sum(relayim_message_store_total)", "sum(relayim_message_route_total)", "sum(relayim_message_delivery_duration_seconds_count)"} {
		waitValue(t, prometheus, query, func(value float64) bool { return value > 0 })
	}

	_ = wsA.Close()
	_ = wsB.Close()
	waitValue(t, prometheus, "sum(relayim_websocket_connections)", func(value float64) bool { return value <= baseline })
}

func registerUser(t *testing.T, gateway, verification, suffix string) smokeUser {
	t.Helper()
	account := fmt.Sprintf("observability-%s-%d@example.com", suffix, time.Now().UnixNano())
	getJSON(t, gateway+"/api/user/sendCaptcha?purpose=register&account="+url.QueryEscape(account), "", nil)
	var code string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		file, err := os.Open(verification)
		if err == nil {
			scanner := bufio.NewScanner(file)
			for scanner.Scan() {
				parts := strings.Split(scanner.Text(), "|")
				if len(parts) >= 3 && parts[0] == account && parts[1] == "register" {
					code = parts[2]
				}
			}
			_ = file.Close()
		}
		if len(code) == 6 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(code) != 6 {
		t.Fatalf("verification code was not delivered for %s", account)
	}
	var response struct {
		Data struct {
			UserID int64  `json:"userId"`
			Token  string `json:"token"`
		} `json:"data"`
	}
	postJSON(t, gateway+"/api/user/register", "", map[string]any{"account": account, "password": "Relay1234", "confirmPassword": "Relay1234", "code": code, "nickname": "Observability " + suffix}, &response)
	if response.Data.UserID <= 0 || response.Data.Token == "" {
		t.Fatal("registration did not return identity and token")
	}
	return smokeUser{ID: response.Data.UserID, Token: response.Data.Token, Account: account}
}

func dialWebSocket(t *testing.T, endpoint, origin, token string) *websocket.Conn {
	t.Helper()
	connection, response, err := websocket.DefaultDialer.Dial(endpoint, http.Header{"Origin": []string{origin}, "Authorization": []string{"Bearer " + token}})
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("WebSocket dial status=%d: %v", status, err)
	}
	return connection
}

func getJSON(t *testing.T, endpoint, token string, output any) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	doJSON(t, request, token, output)
}

func postJSON(t *testing.T, endpoint, token string, input, output any) {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	doJSON(t, request, token, output)
}

func doJSON(t *testing.T, request *http.Request, token string, output any) {
	t.Helper()
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		t.Fatalf("%s %s returned %d: %s", request.Method, request.URL, response.StatusCode, body)
	}
	if output != nil && json.Unmarshal(body, output) != nil {
		t.Fatalf("decode %s: %s", request.URL, body)
	}
}

func queryValue(t *testing.T, prometheus, query string) float64 {
	t.Helper()
	endpoint := prometheus + "/api/v1/query?query=" + url.QueryEscape(query)
	var response struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Value []any `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	getJSON(t, endpoint, "", &response)
	if response.Status != "success" || len(response.Data.Result) == 0 || len(response.Data.Result[0].Value) < 2 {
		return 0
	}
	value, _ := strconv.ParseFloat(fmt.Sprint(response.Data.Result[0].Value[1]), 64)
	return value
}

func waitValue(t *testing.T, prometheus, query string, accepted func(float64) bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if value := queryValue(t, prometheus, query); accepted(value) {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("PromQL condition did not pass: %s (last=%v)", query, queryValue(t, prometheus, query))
}

func requiredEnv(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is required", name)
	}
	return value
}
