package chat

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/logsafe"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type testObjects struct {
	body []byte
}

func (o testObjects) PutChat(context.Context, string, string, []byte) error {
	return errors.New("unexpected PUT")
}

func (o testObjects) ReadChat(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(o.body)), nil
}

func TestDownloadRejectsDamagedObjectBeforeHeaders(t *testing.T) {
	const content = "private attachment"
	expected := checksum([]byte(content))
	tests := []struct {
		name string
		body string
	}{
		{"truncated", content[:len(content)-1]},
		{"modified", content[:len(content)-1] + "X"},
		{"trailing bytes", content + "X"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			key := strings.Repeat("a", 32)
			mock.ExpectQuery("SELECT a.file_id.*FROM chat_attachment").
				WithArgs(int64(1), key, int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"file_id", "file_name", "byte_size", "media_type", "digest"}).
					AddRow(key, "notes.txt", len(content), "application/octet-stream", expected))
			var logs bytes.Buffer
			h, err := New(sqlx.NewSqlConnFromDB(db), testObjects{body: []byte(tt.body)}, "test", logsafe.New(&logs, logsafe.Options{}))
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, "/api/user/chat/file?sessionId=7&fileId="+key, nil)
			w := httptest.NewRecorder()
			ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: 1, SessionID: "test"})
			h.ServeHTTP(w, r.WithContext(ctx))
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Content-Disposition") != "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
				t.Fatalf("unexpected response on failed integrity check: %d", w.Code)
			}
			if strings.Contains(logs.String()+w.Body.String(), "private attach") {
				t.Fatal("object content exposed")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReadAttachmentEnforcesActualSizeAndPreservesErrors(t *testing.T) {
	content := []byte("海边")
	for _, hint := range []int64{-1, 0, 1, int64(len(content)), 1 << 60} {
		got, err := readAttachment(bytes.NewReader(content), hint)
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("hint %d: %v", hint, err)
		}
	}
	tooBig := make([]byte, chatmsg.MaxFile+1)
	if got, err := readAttachment(bytes.NewReader(tooBig), chatmsg.MaxUpload); !errors.Is(err, errLimit) || got != nil {
		t.Fatalf("size limit not enforced: %v", err)
	}
	limited := http.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(bytes.NewReader(content)), 1)
	if got, err := readAttachment(limited, -1); !errors.Is(err, errLimit) || got != nil {
		t.Fatalf("unexpected multipart size failure: %v", err)
	}
	interrupted := io.MultiReader(bytes.NewReader(content), iotest.ErrReader(io.ErrUnexpectedEOF))
	if got, err := readAttachment(interrupted, 200); !errors.Is(err, io.ErrUnexpectedEOF) || got != nil {
		t.Fatalf("read failure must stay retryable: %v", err)
	}
}

func BenchmarkAttachmentRead(b *testing.B) {
	for _, n := range []int{1024, 1024 << 10, chatmsg.MaxFile} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			source := bytes.Repeat([]byte{'a'}, n)
			b.ReportAllocs()
			b.SetBytes(int64(n))
			for b.Loop() {
				r := bytes.NewReader(source)
				data, err := readAttachment(r, int64(n))
				if err != nil || len(data) != n {
					b.Fatal("read error")
				}
			}
		})
	}
}
