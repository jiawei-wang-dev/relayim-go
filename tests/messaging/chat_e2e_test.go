package messaging_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
)

// Run against a fresh private conversation A↔B and a group owned by A
// containing B. C must not be a member of the private conversation.
func TestChatToolsRealServices(t *testing.T) {
	if os.Getenv("RELAYIM_TEST_CHAT") != "1" {
		t.Skip("requires isolated live chat fixture")
	}
	get := func(key string) string { return os.Getenv("RELAYIM_TEST_" + key) }
	single, group := get("SINGLE_SESSION"), get("GROUP_SESSION")
	base := get("GATEWAY_URL") + "/api/"
	a, b, c := get("TOKEN_A"), get("TOKEN_B"), get("TOKEN_C")
	conn := dial(t, get("WS_A"), a)
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close chat socket: %v", err)
		}
	})
	httpClient := http.Client{Timeout: 25 * time.Second}
	request := func(t *testing.T, token, path string, body any, want int) []byte {
		t.Helper()
		method, typ := "GET", "application/json"
		buf := &bytes.Buffer{}
		if body != nil {
			method = "POST"
			if raw, ok := body.([]byte); ok {
				writer := multipart.NewWriter(buf)
				part, err := writer.CreateFormFile("file", "行程 & 预算.txt")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write(raw); err != nil {
					t.Fatal(err)
				}
				if err = writer.Close(); err != nil {
					t.Fatal(err)
				}
				typ = writer.FormDataContentType()
			} else if err := json.NewEncoder(buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequest(method, base+path, buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", typ)
		}
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		if closeErr := res.Body.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s status=%d want=%d", strings.SplitN(path, "?", 2)[0], res.StatusCode, want)
		}
		if want != 200 || strings.HasPrefix(path, "user/chat/file?") {
			return raw
		}
		var envelope struct {
			Code int
			Data json.RawMessage
		}
		if json.Unmarshal(raw, &envelope) != nil || envelope.Code != 0 {
			t.Fatal("invalid response envelope")
		}
		return envelope.Data
	}
	call := func(token, path string, body any, want int) []byte {
		t.Helper()
		return request(t, token, path, body, want)
	}
	check := func(body []byte, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !bytes.Contains(body, []byte(part)) {
				t.Fatalf("missing %q in %.300s", part, body)
			}
		}
	}
	details := func(d chatmsg.Detail) string {
		raw, err := chatmsg.Encode(d)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	client := fmt.Sprintf("file-%d", time.Now().UnixNano())
	upload := "user/chat/upload?sessionId=" + single + "&clientMessageId=" + client
	data := bytes.Repeat([]byte("这是真实附件。\n"), 110000)
	call(c, upload, data[:1], 403)
	const simultaneous = 3
	var attempts [simultaneous][]byte
	t.Run("concurrent-upload", func(t *testing.T) {
		for i := range simultaneous {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				attempts[i] = request(t, a, upload, data, 200)
			})
		}
	})
	raw := attempts[0]
	for _, v := range attempts[1:] {
		if !bytes.Equal(v, raw) {
			t.Fatal("concurrent retries returned different objects")
		}
	}
	var f chatmsg.File
	if err := json.Unmarshal(raw, &f); err != nil || f.Size != int64(len(data)) || f.Name != "行程 & 预算.txt" {
		t.Fatalf("metadata %s %v", raw, err)
	}
	if !bytes.Equal(raw, call(a, upload, data, 200)) {
		t.Fatal("retry did not recover the same object")
	}
	call(a, upload, data[:10], 409)
	download := "user/chat/file?sessionId=" + single + "&fileId=" + f.ID
	call(b, download, nil, 404)
	call(a, download, nil, 404)
	call(a, "user/chat/upload?sessionId="+group+"&clientMessageId="+client, data, 409)
	call(a, "user/chat/upload?sessionId="+single+"&clientMessageId=empty-"+client, []byte{}, 413)
	userB := requiredInt64(t, "RELAYIM_TEST_USER_B")
	frame := map[string]any{"clientMessageId": client, "sessionId": single, "receiverId": userB, "sessionType": 0, "type": chatmsg.Rich}
	forged := f
	forged.Name = "fake.pdf"
	frame["content"] = details(chatmsg.Detail{File: &forged})
	if ack := sendRaw(t, conn, frame); ack.Success || ack.Code != "INVALID_MESSAGE_DETAIL" {
		t.Fatalf("forged file: %+v", ack)
	}
	frame["content"] = details(chatmsg.Detail{File: &f})
	accepted := send(t, conn, frame)
	waitStored(t, []int64{accepted.MessageID})
	mid := strconv.FormatInt(accepted.MessageID, 10)
	pull := func() []byte {
		return call(b, "offline/messages?idFormat=string", map[string]string{"sessionId": single}, 200)
	}
	check(pull(), mid, f.ID)
	if !bytes.Equal(call(b, download, nil, 200), data) {
		t.Fatal("offline download differs from uploaded bytes")
	}
	call(c, download, nil, 404)
	t.Log("multipart >1 MiB, retry/conflict, forged metadata, unpublished/private object denial and offline bytes OK")
	save := map[string]any{"sessionId": single, "messageId": mid, "saved": true}
	call(b, "user/chat/favorite", save, 200)
	call(b, "user/chat/favorite", save, 200)
	call(c, "user/chat/favorite", save, 403)
	save["saved"] = false
	call(b, "user/chat/favorite", save, 200)
	call(b, "user/chat/favorite", save, 200)
	check(call(b, "user/chat/library?kind=favorites", nil, 200), `"items":[]`)
	save["saved"] = true
	call(b, "user/chat/favorite", save, 200)
	call(b, "user/chat/state?sessionId="+single+"&ids="+mid+","+mid, nil, 400)
	call(a, "user/chat/revise", map[string]any{"sessionId": single, "messageId": mid, "action": "edit", "text": "fake", "revision": 0}, 400)
	check(call(b, "user/chat/library?kind=favorites", nil, 200), mid)
	check(call(b, "user/chat/thread?kind=context&sessionId="+single+"&messageId="+mid, nil, 200), mid)
	check(call(b, "user/chat/state?sessionId="+single+"&ids="+mid, nil, 200), `"saved":true`)
	change := map[string]any{"sessionId": single, "messageId": mid, "action": "recall", "revision": 0}
	call(b, "user/chat/revise", change, 403)
	call(a, "user/chat/revise", change, 200)
	call(b, download, nil, 404)
	if bytes.Contains(call(b, "user/chat/library?kind=favorites", nil, 200), []byte(mid)) {
		t.Fatal("favorite survived recall")
	}
	if bytes.Contains(pull(), []byte(f.ID)) {
		t.Fatal("offline projection disclosed recalled file")
	}
	history := call(b, "offline/historical/messages?idFormat=string", map[string]any{"sessionId": single, "beforeCreatedTime": time.Now().Add(time.Hour).UTC(), "beforeMessageId": "9223372036854775807", "limit": 100}, 200)
	check(history, mid, "recalled")
	if bytes.Contains(history, []byte(f.ID)) {
		t.Fatal("history exposed recalled object")
	}
	deleteAcceptedCache(t, requiredInt64(t, "RELAYIM_TEST_USER_A"), client)
	if retry := send(t, conn, frame); retry.MessageID != accepted.MessageID || retry.Code != "DUPLICATE" {
		t.Fatal("recall broke durable idempotency")
	}
	t.Log("favorite visibility, direct context, owner-only recall, projection and durable idempotency OK")
	board := map[string]any{"sessionId": group, "revision": 0, "text": "周六出发"}
	call(b, "user/chat/announcement", board, 403)
	check(call(a, "user/chat/announcement", board, 200), "周六出发")
	call(a, "user/chat/announcement", board, 409)
	check(call(b, "user/chat/state?sessionId="+group, nil, 200), "周六出发")
	call(a, "user/chat/announcement", map[string]any{"sessionId": group, "revision": 1}, 400)
	call(a, "user/chat/announcement", map[string]any{"sessionId": group, "revision": 1, "text": nil}, 400)
	board["revision"], board["text"] = 1, ""
	call(a, "user/chat/announcement", board, 200)
	mention := map[string]any{"sessionId": group, "sessionType": 1, "type": chatmsg.Rich, "clientMessageId": "group-" + client,
		"content": details(chatmsg.Detail{Text: "@外部", Mentions: []string{"1"}})}
	if ack := sendRaw(t, conn, mention); ack.Success || ack.Code != "INVALID_MESSAGE_DETAIL" {
		t.Fatalf("nonmember mention %+v", ack)
	}
	mention["content"] = details(chatmsg.Detail{Text: "@同行 一起出发", Mentions: []string{get("USER_B")}})
	root := send(t, conn, mention)
	waitStored(t, []int64{root.MessageID})
	target := strconv.FormatInt(root.MessageID, 10)
	check(call(b, "user/chat/library?kind=mentions", nil, 200), target)
	check(call(b, "user/chat/library?kind=badges&ids="+mid, nil, 200), mid, target, "recalled")
	check(call(c, "user/chat/library?kind=badges&ids="+mid, nil, 200), `"changes":[]`)
	call(c, "user/chat/thread?kind=context&sessionId="+single+"&messageId="+mid, nil, 404)
	comment := map[string]any{"sessionId": group, "sessionType": 1, "type": chatmsg.Comment, "clientMessageId": "comment-" + client,
		"content": details(chatmsg.Detail{Text: "我来开车"}), "replyMessageId": mid}
	if ack := sendRaw(t, conn, comment); ack.Success || ack.Code != "INVALID_REPLY_TARGET" {
		t.Fatalf("cross-chat comment %+v", ack)
	}
	comment["replyMessageId"] = target
	reply := send(t, conn, comment)
	waitStored(t, []int64{reply.MessageID})
	thread := "user/chat/thread?sessionId=" + group + "&messageId=" + target
	check(call(b, thread, nil, 200), "我来开车", `"comments":1`)
	edit := map[string]any{"sessionId": group, "messageId": target, "action": "edit", "text": "改到周日", "revision": 0}
	call(b, "user/chat/revise", edit, 403)
	call(a, "user/chat/revise", edit, 200)
	call(a, "user/chat/revise", edit, 409)
	check(call(b, thread, nil, 200), "改到周日", "我来开车")
	if bytes.Contains(call(b, "user/chat/library?kind=mentions", nil, 200), []byte(target)) {
		t.Fatal("old mention survived edit")
	}
	check(call(b, "user/chat/state?sessionId="+group, nil, 200), "改到周日")
	edit["revision"] = 1
	edit["text"] = "@同行 还是周日"
	edit["mentions"] = []string{get("USER_B")}
	call(a, "user/chat/revise", edit, 200)
	check(call(b, "user/chat/library?kind=mentions", nil, 200), target)
	cid := strconv.FormatInt(reply.MessageID, 10)
	nested := map[string]any{"sessionId": group, "sessionType": 1, "type": chatmsg.Comment, "clientMessageId": "nest-" + client, "content": details(chatmsg.Detail{Text: "嵌套回复"}), "replyMessageId": cid}
	if ack := sendRaw(t, conn, nested); ack.Success || ack.Code != "INVALID_MESSAGE_DETAIL" {
		t.Fatalf("nested comment: %s", ack.Code)
	}
	mutation := map[string]any{"sessionId": group, "messageId": cid, "action": "edit", "revision": 0, "text": "我帮你们带早餐"}
	call(a, "user/chat/revise", mutation, 200)
	check(call(b, thread, nil, 200), "我帮你们带早餐", `"comments":1`)
	mutation["action"] = "recall"
	mutation["revision"] = 1
	call(a, "user/chat/revise", mutation, 400)
	delete(mutation, "text")
	call(a, "user/chat/revise", mutation, 200)
	check(call(b, thread, nil, 200), `"comments":0`)
	call(a, "user/chat/revise", map[string]any{"sessionId": group, "messageId": target, "revision": 2, "action": "recall"}, 200)
	nested["replyMessageId"] = target
	if ack := sendRaw(t, conn, nested); ack.Success || ack.Code != "INVALID_MESSAGE_DETAIL" {
		t.Fatalf("comment on recalled root: %s", ack.Code)
	}
	check(call(b, "user/chat/library?kind=badges", nil, 200), `"items":[]`)
	t.Log("announcement permissions and stale writes, real mentions, comment scoping, indexed replies and revisions OK")
}
