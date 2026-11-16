package offline

import (
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

func TestSummaryReturnsOwnReadCursorAndSeparateSyncBacklogWithExactIDs(t *testing.T) {
	created := time.Date(2026, 11, 16, 0, 0, 0, 124000000, time.UTC)
	repository := &fakeRepository{summaries: []Summary{{SessionID: 726913028331520150, LastMessageID: 726913028331520160,
		CreatedTime: created, Unread: 0, LastReadMessageID: 726913028331520100, LastReadMessageCreatedTime: &created, UnreadMessageCount: 20}}}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodGet, "/api/offline/data?idFormat=string", "", 1))
	var value struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil || len(value.Data) != 1 {
		t.Fatalf("body=%s err=%v", response.Body.String(), err)
	}
	row := value.Data[0]
	if row["SessionID"] != "726913028331520150" || row["LastMessageID"] != "726913028331520160" || row["lastReadMessageId"] != "726913028331520100" || row["Unread"] != float64(0) || row["unreadMessageCount"] != float64(20) || row["lastReadMessageCreatedTime"] != created.Format(time.RFC3339Nano) {
		t.Fatalf("summary=%#v", row)
	}
}

func signedRequest(t *testing.T, signer *auth.IdentitySigner, method, path, body string, userID int64) *http.Request {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if err := signer.Inject(request, auth.Identity{UserID: userID, SessionID: "session-token"}); err != nil {
		t.Fatal(err)
	}
	return request
}
func TestNotificationPathUserIDCannotBeForged(t *testing.T) {
	repository := &fakeRepository{}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodGet, "/api/offline/notification/99/unread", "", 7))
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
func TestPullResponseLossAndACKThroughHTTP(t *testing.T) {
	now := time.Now()
	repository := &fakeRepository{messages: []generated.Message{{MessageId: 11, SessionId: 9, CreatedTime: now}}}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	body := `{"sessionId":9}`
	for attempt := 0; attempt < 2; attempt++ {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, signedRequest(t, signer, http.MethodPost, "/api/offline/messages", body, 7))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"messageId":11`) {
			t.Fatalf("attempt=%d status=%d body=%s", attempt, response.Code, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodPost, "/api/offline/messages/ack", `{"sessionId":9,"lastAckMessageId":11}`, 7))
	if response.Code != http.StatusOK || repository.ack != 11 {
		t.Fatalf("status=%d ack=%d body=%s", response.Code, repository.ack, response.Body.String())
	}
}

func TestOfflineACKAcceptsAndReturnsExactStringID(t *testing.T) {
	const messageID = int64(726913028331520001)
	repository := &fakeRepository{messages: []generated.Message{{MessageId: messageID, SessionId: 9}}}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodPost, "/api/offline/messages/ack?idFormat=string",
		`{"sessionId":"9","lastAckMessageId":"726913028331520001"}`, 7))
	if response.Code != http.StatusOK || repository.ack != messageID ||
		!strings.Contains(response.Body.String(), `"lastAckMessageId":"726913028331520001"`) {
		t.Fatalf("status=%d ack=%d body=%s", response.Code, repository.ack, response.Body.String())
	}
}

func TestPullAndNotificationMarkJSONShapes(t *testing.T) {
	now := time.Now().UTC()
	repository := &fakeRepository{
		messages:      []generated.Message{{MessageId: 11, ClientMessageId: sql.NullString{String: "client-11", Valid: true}, SessionId: 9, SenderId: 7, Type: 1, Content: "hello", SessionType: 1, CreatedTime: now}},
		notifications: []generated.SystemNotification{{Id: 3}},
	}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })

	pullResponse := httptest.NewRecorder()
	handler.ServeHTTP(pullResponse, signedRequest(t, signer, http.MethodPost, "/api/offline/messages", `{"sessionId":9}`, 7))
	var pull struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(pullResponse.Body.Bytes(), &pull); err != nil {
		t.Fatal(err)
	}
	messages, ok := pull.Data["messages"].([]any)
	if !ok || len(messages) != 1 {
		t.Fatalf("messages shape=%T value=%v", pull.Data["messages"], pull.Data["messages"])
	}
	message, ok := messages[0].(map[string]any)
	if !ok {
		t.Fatalf("message shape=%T", messages[0])
	}
	for field, kind := range map[string]string{"messageId": "number", "clientMessageId": "string", "sessionId": "number", "senderId": "number", "type": "number", "content": "string", "sessionType": "number", "createdTime": "string"} {
		value, present := message[field]
		if !present || jsonKind(value) != kind {
			t.Fatalf("message.%s kind=%s value=%v, want %s", field, jsonKind(value), value, kind)
		}
	}
	for _, field := range []string{"delivered", "deliveredAt", "read", "readAt"} {
		if _, present := message[field]; present {
			t.Fatalf("Offline Pull must not expose History ACK field %s: %#v", field, message)
		}
	}
	if jsonKind(pull.Data["lastAckMessageId"]) != "number" || jsonKind(pull.Data["unreadOfflineCount"]) != "number" {
		t.Fatalf("pull cursor/count types: %#v", pull.Data)
	}

	markResponse := httptest.NewRecorder()
	handler.ServeHTTP(markResponse, signedRequest(t, signer, http.MethodPost, "/api/offline/notification/7/read/3", "", 7))
	var mark struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(markResponse.Body.Bytes(), &mark); err != nil {
		t.Fatal(err)
	}
	if jsonKind(mark.Data["updated"]) != "number" {
		t.Fatalf("notification mark shape=%#v", mark.Data)
	}
}

func jsonKind(value any) string {
	switch value.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case nil:
		return "null"
	default:
		return "unknown"
	}
}
func TestReadinessRequiresAllComponents(t *testing.T) {
	service, _ := NewService(&fakeRepository{}, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return false })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d", response.Code)
	}
}

func TestLegacyTimeOnlyHistoryUsesMaximumMessageIDCursor(t *testing.T) {
	repository := &fakeRepository{}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	response := httptest.NewRecorder()
	body := `{"sessionId":9,"time":"2026-07-22T01:02:03Z"}`
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodPost, "/api/offline/historical/messages", body, 7))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if repository.beforeID != math.MaxInt64 {
		t.Fatalf("legacy cursor beforeMessageId=%d, want MaxInt64", repository.beforeID)
	}
}

func TestSingleHistoryJSONIncludesOnlyApplicableAckState(t *testing.T) {
	now := time.Date(2026, 8, 18, 1, 2, 3, 456000000, time.UTC)
	deliveredAt := now.Add(time.Second)
	repository := &fakeRepository{
		historyConfigured: true,
		historySession:    HistorySession{SessionType: 0, PeerUserID: 2},
		messages: []generated.Message{
			{MessageId: 100, SenderId: 1, SessionId: 9, SessionType: 0, Content: "outbound", CreatedTime: now},
			{MessageId: 101, SenderId: 2, SessionId: 9, SessionType: 0, Content: "inbound", CreatedTime: now.Add(-time.Millisecond)},
		},
		receipts:        map[int64]DeliveryReceipt{100: {MessageID: 100, DeliveredAt: deliveredAt}},
		readPosition:    ReadPosition{MessageID: 100, CreatedTime: now},
		hasReadPosition: true,
	}
	service, _ := NewService(repository, &fakeCache{})
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	response := httptest.NewRecorder()
	body := `{"sessionId":9,"beforeCreatedTime":"2026-08-18T02:00:00Z","beforeMessageId":999}`
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodPost, "/api/offline/historical/messages", body, 1))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var value struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil || len(value.Data) != 2 {
		t.Fatalf("data=%#v err=%v", value.Data, err)
	}
	byID := make(map[int64]map[string]any, len(value.Data))
	for _, message := range value.Data {
		byID[int64(message["messageId"].(float64))] = message
	}
	outbound := byID[100]
	if outbound["delivered"] != true || outbound["read"] != true || outbound["deliveredAt"] != deliveredAt.Format(time.RFC3339Nano) {
		t.Fatalf("outbound ACK state=%#v", outbound)
	}
	if _, ok := outbound["readAt"]; ok {
		t.Fatalf("per-message readAt must not be exposed: %#v", outbound)
	}
	inbound := byID[101]
	for _, field := range []string{"delivered", "deliveredAt", "read"} {
		if _, ok := inbound[field]; ok {
			t.Fatalf("inbound message contains %s: %#v", field, inbound)
		}
	}
}
