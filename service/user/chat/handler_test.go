package chat

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
)

func TestAttachmentNameAndSniffing(t *testing.T) {
	for _, name := range []string{"", ".", "..", " \t ", "\\path", "x/y", "报告\u202egnp.pdf", "a\nb", "a\x00b", strings.Repeat("界", 86)} {
		if safeName(name) {
			t.Fatalf("name %q accepted", name)
		}
	}
	data := []byte("<svg>drawing</svg>")
	file, err := newFile("图片.jpg", data)
	if err != nil || file.MIME != "application/octet-stream" || file.SHA256 != checksum(data) || !chatmsg.ValidFileID(file.ID) {
		t.Fatalf("file metadata: %v", err)
	}
	if _, err = newFile("empty", nil); !errors.Is(err, errLimit) {
		t.Fatal("empty file accepted")
	}
	if _, err = newFile("large", make([]byte, chatmsg.MaxFile+1)); !errors.Is(err, errLimit) {
		t.Fatal("large file accepted")
	}
}

func TestIDBatch(t *testing.T) {
	for _, bad := range []string{"0", "08", "+8", "8.5", " 1", "1,2,1", "2,", "1,-2", "9223372036854775808", strings.Repeat("4,", 200) + "9"} {
		if _, _, err := idsArg(bad); !errors.Is(err, chatmsg.ErrInvalid) {
			t.Fatalf("invalid ids %q", bad)
		}
	}
	numbers := make([]string, 200)
	for i := range numbers {
		numbers[i] = strconv.Itoa(i + 1)
	}
	rows, query, err := idsArg(strings.Join(numbers, ","))
	if err != nil || len(rows) != 200 || strings.Count(query, "?") != 200 || rows[199] != int64(200) {
		t.Fatal("invalid upper bound")
	}
}

func TestHandlerRejectsUntrustedIdentityAndInvalidEnvelope(t *testing.T) {
	var log bytes.Buffer
	h := &Handler{logger: logsafe.New(&log, logsafe.Options{})}
	request := httptest.NewRequest(http.MethodPost, "/api/user/chat/favorite", strings.NewReader(`{"sessionId":"1","senderId":"untrusted-value"}`))
	request.Header.Set("Authorization", "Bearer untrusted-value")
	request.Header.Set(chatmsg.RequestHeader, "local-correlation")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unsigned HTTP: %d", response.Code)
	}
	ctx := auth.WithIdentity(request.Context(), auth.Identity{UserID: 2, SessionID: "test"})
	response = httptest.NewRecorder()
	h.ServeHTTP(response, request.WithContext(ctx))
	if response.Code != http.StatusBadRequest || response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("invalid request not rejected")
	}
	if !strings.Contains(log.String(), "local-correlation") || !strings.Contains(log.String(), "favorite") || strings.Contains(log.String()+response.Body.String(), "untrusted-value") {
		t.Fatal("failure correlation or redaction missing")
	}
}

func TestCommandRequiresExplicitActionAndContent(t *testing.T) {
	text, yes := "", true
	for _, tc := range []struct {
		path string
		body command
		want bool
	}{
		{"announcement", command{Session: 1}, false},
		{"announcement", command{Session: 1, Text: &text}, true},
		{"favorite", command{Session: 1, Message: 2}, false},
		{"favorite", command{Session: 1, Message: 2, Saved: &yes}, true},
		{"revise", command{Session: 1, Message: 2, Action: edit}, false},
		{"revise", command{Session: 1, Message: 2, Action: recall, Saved: &yes}, false},
		{"revise", command{Session: 1, Message: 2, Action: recall}, true},
	} {
		if got := tc.body.valid(tc.path); got != tc.want {
			t.Errorf("%s valid=%v want=%v", tc.path, got, tc.want)
		}
	}
}

func BenchmarkMaximumHintIDs(b *testing.B) {
	ids := make([]string, 200)
	for i := range ids {
		ids[i] = strconv.FormatInt(9000000000000000000+int64(i), 10)
	}
	raw := strings.Join(ids, ",")
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := idsArg(raw); err != nil {
			b.Fatal(err)
		}
	}
}
