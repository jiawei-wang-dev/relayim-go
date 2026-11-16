package wireid

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStringIDsRoundTrip(t *testing.T) {
	const exact = "726913028331520001"
	payload, err := StringIDs([]byte(`{"payload":{"messageId":` + exact + `,"sessionId":9223372036854775807,"type":1,"content":"123"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Payload struct {
			MessageID string `json:"messageId"`
			SessionID ID     `json:"sessionId"`
			Type      int    `json:"type"`
			Content   string `json:"content"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(payload, &result); err != nil || result.Payload.MessageID != exact ||
		int64(result.Payload.SessionID) != 9223372036854775807 || result.Payload.Type != 1 || result.Payload.Content != "123" {
		t.Fatalf("round trip = %+v err=%v", result, err)
	}
}

func TestNormalizeOfflineRequestPreservesIntegerPrecision(t *testing.T) {
	handler := NormalizeOfflineRequest(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			SessionID int64 `json:"sessionId"`
			BeforeID  int64 `json:"beforeMessageId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.SessionID != 726913028331520001 || request.BeforeID != 9223372036854775807 {
			t.Fatalf("request=%+v", request)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, input := range []string{
		`{"sessionId":"726913028331520001","beforeMessageId":"9223372036854775807"}`,
		`{"sessionId":726913028331520001,"beforeMessageId":9223372036854775807}`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(input))
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != http.StatusNoContent {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
	}
}
