package offline

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/service/model/generated"
)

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
