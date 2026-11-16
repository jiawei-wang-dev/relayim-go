package offline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
)

func TestSummaryPaginationBeyond100AndStrictCursor(t *testing.T) {
	repository := &fakeRepository{summaries: make([]Summary, 105)}
	for i := range repository.summaries {
		repository.summaries[i] = Summary{SessionID: int64(726913028331520000 + i), UnreadMessageCount: 1}
	}
	service, _ := NewService(repository, &fakeCache{})
	first, err := service.SummaryPage(context.Background(), 1, 0, 100)
	if err != nil || len(first.Items) != 100 || !first.HasMore || first.NextSessionID != repository.summaries[99].SessionID {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	last, err := service.SummaryPage(context.Background(), 1, first.NextSessionID, 100)
	if err != nil || len(last.Items) != 5 || last.HasMore {
		t.Fatalf("last=%+v err=%v", last, err)
	}
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	handler, _ := NewHandler(service, signer, func() bool { return true })
	for _, query := range []string{"limit=0", "limit=101", "afterSessionId=-1", "afterSessionId=900000000000000000000", "afterSessionId=01"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, signedRequest(t, signer, http.MethodGet, "/api/offline/sessions?"+query, "", 1))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d", query, response.Code)
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, signedRequest(t, signer, http.MethodGet, fmt.Sprintf("/api/offline/sessions?idFormat=string&limit=100"), "", 1))
	var value struct {
		Data struct {
			Next  string           `json:"nextSessionId"`
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil || value.Data.Next != "726913028331520099" {
		t.Fatalf("body=%s err=%v", response.Body.String(), err)
	}
	unsigned := httptest.NewRecorder()
	handler.ServeHTTP(unsigned, httptest.NewRequest(http.MethodGet, "/api/offline/sessions", nil))
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned summaries status=%d, want 401", unsigned.Code)
	}
}
