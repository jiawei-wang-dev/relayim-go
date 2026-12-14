package contracts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/restserver"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen"
	"github.com/jiawei-wang-dev/relayim-go/service/offline"
)

func TestSummaryPageContractMatchesActualProjection(t *testing.T) {
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	value := offline.SummaryPage{Items: []offline.Summary{{SessionID: 726913028331520001, LastMessageID: 726913028331520002, Content: "summary", CreatedTime: now, Unread: 3, LastReadMessageID: 726913028331520000, LastReadMessageCreatedTime: &now, UnreadMessageCount: 2}}, NextSessionID: 726913028331520001, HasMore: true}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var contract httpgen.SummaryPageResponse
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		t.Fatalf("summary projection does not match contract: %v", err)
	}
	if len(contract.Items) != 1 || contract.Items[0].SessionId != value.Items[0].SessionID || contract.Items[0].LastMessageId != value.Items[0].LastMessageID || contract.Items[0].Unread != 3 || contract.Items[0].UnreadMessageCount != 2 || contract.NextSessionId != value.NextSessionID || !contract.HasMore {
		t.Fatalf("summary projection lost fields: %+v", contract)
	}
}

func TestGeneratedRoutesUseRuntimeLogicAdapter(t *testing.T) {
	called := false
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/api/user/sendCaptcha" {
			t.Fatalf("adapter received path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	routes := httpgen.Routes(httpgen.ScopeGateway, adapter)
	if len(routes) != 49 {
		t.Fatalf("gateway generated route count = %d, want 49", len(routes))
	}
	var target http.Handler
	for _, route := range routes {
		if route.Method == http.MethodGet && route.Path == "/api/user/sendCaptcha" {
			target = route.Handler
			break
		}
	}
	if target == nil {
		t.Fatal("generated sendCaptcha route is missing")
	}
	request := httptest.NewRequest(http.MethodGet, "/api/user/sendCaptcha?account=a@example.test", nil)
	response := httptest.NewRecorder()
	target.ServeHTTP(response, request)
	if !called {
		t.Fatal("generated Handler did not invoke Logic runtime adapter")
	}
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestAccountAndManagementBodiesReachGeneratedRuntimeUnchanged(t *testing.T) {
	// Exercise the generated parser, not a permissive fake HTTP API. The
	// authenticated runtime owns identity and validates the password pair.
	for _, scope := range []httpgen.Scope{httpgen.ScopeGateway, httpgen.ScopeUser} {
		for _, test := range []struct{ path, body string }{
			{"/api/user/updatePassword", `{"oldPassword":"Relay1234","newPassword":"Relay5678"}`},
			{"/api/user/updatePassword", `{"password":"Relay1234","confirmPassword":"Relay5678"}`},
			{"/api/user/update/avatar", `{"uri":"http://localhost:9000/relayim/avatar/42/owned.png"}`},
			{"/api/group/kick", `{"sessionId":"726913028331520155","operatorId":726913028331520156,"memberIds":[726913028331520157]}`},
		} {
			t.Run(string(scope)+test.path+test.body[:12], func(t *testing.T) {
				called := false
				adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					var body bytes.Buffer
					if _, err := body.ReadFrom(r.Body); err != nil {
						t.Fatal(err)
					}
					if body.String() != test.body {
						t.Fatalf("body was changed: %s", body.String())
					}
					w.WriteHeader(http.StatusNoContent)
				})
				for _, route := range httpgen.Routes(scope, adapter) {
					if route.Method != http.MethodPost || route.Path != test.path {
						continue
					}
					req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
					req.Header.Set("Content-Type", "application/json")
					res := httptest.NewRecorder()
					route.Handler(res, req)
					if !called || res.Code != http.StatusNoContent {
						t.Fatalf("generated parser rejected runtime body: status=%d body=%s", res.Code, res.Body.String())
					}
				}
				if !called {
					t.Fatal("generated route missing")
				}
			})
		}
	}
}

func TestGeneratedOfflinePullAcceptsStoredCursorDefaults(t *testing.T) {
	called := false
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	var target http.Handler
	for _, route := range httpgen.Routes(httpgen.ScopeOffline, adapter) {
		if route.Method == http.MethodPost && route.Path == "/api/offline/messages" {
			target = route.Handler
			break
		}
	}
	if target == nil {
		t.Fatal("generated offline pull route is missing")
	}
	request := httptest.NewRequest(http.MethodPost, "/api/offline/messages", strings.NewReader(`{"sessionId":726913028331520000}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	target.ServeHTTP(response, request)
	if !called {
		t.Fatalf("minimal offline pull did not reach runtime adapter: status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestGeneratedHistoryAcceptsMaxInt64BoundaryCursor(t *testing.T) {
	called := false
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	var target http.Handler
	for _, route := range httpgen.Routes(httpgen.ScopeOffline, adapter) {
		if route.Method == http.MethodPost && route.Path == "/api/offline/historical/messages" {
			target = route.Handler
			break
		}
	}
	if target == nil {
		t.Fatal("generated offline history route is missing")
	}
	for _, cursor := range []string{`9223372036854775807`, `"9223372036854775807"`} {
		called = false
		request := httptest.NewRequest(http.MethodPost, "/api/offline/historical/messages?idFormat=string", strings.NewReader(`{"sessionId":"726913028331520001","beforeCreatedTime":"2099-01-01T00:00:00Z","beforeMessageId":`+cursor+`,"limit":100}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		target.ServeHTTP(response, request)
		if !called || response.Code != http.StatusNoContent {
			t.Fatalf("boundary history request did not reach runtime adapter: status=%d body=%s", response.Code, response.Body.String())
		}
	}
}

func TestGeneratedLogoutAcceptsGatewayAuthoritativeIdentity(t *testing.T) {
	called := false
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	var target http.Handler
	for _, route := range httpgen.Routes(httpgen.ScopeUser, adapter) {
		if route.Method == http.MethodPost && route.Path == "/api/user/logout" {
			target = route.Handler
			break
		}
	}
	if target == nil {
		t.Fatal("generated logout route is missing")
	}
	request := httptest.NewRequest(http.MethodPost, "/api/user/logout", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	target.ServeHTTP(response, request)
	if !called {
		t.Fatalf("logout without legacy userId did not reach runtime adapter: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestGeneratedRouteScopesHaveCanonicalOwnership(t *testing.T) {
	adapter := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, test := range []struct {
		scope httpgen.Scope
		want  int
	}{
		{httpgen.ScopeUser, 38},
		{httpgen.ScopeOffline, 11},

		{httpgen.ScopeGateway, 49},
	} {
		if got := len(httpgen.Routes(test.scope, adapter)); got != test.want {
			t.Fatalf("%s route count = %d, want %d", test.scope, got, test.want)
		}
	}
}

func TestGeneratedLogicContainsNoNotImplementedFallback(t *testing.T) {
	root := repositoryPath(t, "service", "contract", "httpgen", "internal", "logic")
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		contents, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(contents), "ErrNotImplemented") {
			t.Errorf("%s still contains ErrNotImplemented", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHTTPEntrypointsUseGoZeroREST(t *testing.T) {
	for _, command := range []string{"relayim-user-api", "relayim-offline", "relayim-gateway"} {
		path := repositoryPath(t, "cmd", command, "main.go")
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		source := string(contents)
		if strings.Contains(source, "&http.Server") || strings.Contains(source, ".ListenAndServe()") {
			t.Errorf("%s still constructs the legacy net/http runtime", command)
		}
		if !strings.Contains(source, "httpgen.Register(") || !strings.Contains(source, "restserver.New(") {
			t.Errorf("%s does not wire the generated contract into go-zero REST", command)
		}
	}
}

func TestAPIFileRoutesEqualGeneratedRuntimeRoutes(t *testing.T) {
	declared := parseRoutes(t, repositoryPath(t, "api", "relayim.api"))
	adapter := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	runtimeRoutes := httpgen.Routes(httpgen.ScopeGateway, adapter)
	actual := make([]string, 0, len(runtimeRoutes))
	for _, route := range runtimeRoutes {
		actual = append(actual, route.Method+" "+route.Path)
	}
	sort.Strings(actual)
	if strings.Join(declared, "\n") != strings.Join(actual, "\n") {
		t.Fatalf(".api and generated live routes differ\ndeclared:\n%s\nruntime:\n%s", strings.Join(declared, "\n"), strings.Join(actual, "\n"))
	}
}

func TestGroupCreationUsesOneNoTrailingSlashPath(t *testing.T) {
	adapter := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	canonical := false
	trailing := false
	for _, route := range httpgen.Routes(httpgen.ScopeGateway, adapter) {
		if route.Method != http.MethodPost {
			continue
		}
		canonical = canonical || route.Path == "/api/group"
		trailing = trailing || route.Path == "/api/group/"
	}
	if !canonical || trailing {
		t.Fatalf("group creation paths canonical=%t trailing=%t", canonical, trailing)
	}
}

func TestOfflineContractPayloadShapesMatchRuntime(t *testing.T) {
	pull := httpgen.OfflinePullResponse{
		Messages:           []httpgen.OfflineMessageResponse{},
		LastAckMessageId:   7,
		UnreadOfflineCount: 2,
	}
	if pull.Messages == nil || pull.LastAckMessageId != 7 || pull.UnreadOfflineCount != 2 {
		t.Fatal("offline pull contract lost its runtime envelope fields")
	}
	mark := httpgen.NotificationMarkResponse{Updated: 3}
	if mark.Updated != 3 {
		t.Fatal("notification mark contract lost updated count")
	}
}

func TestAll49RoutesReachGeneratedHandlerLogicRuntimeOverHTTP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}

	reached := make(chan string, 64)
	adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNoContent)
	})
	runtime, err := restserver.New("relayim-contract-live-test", address, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	httpgen.Register(runtime.Server(), httpgen.ScopeGateway, adapter)
	serveErrors := runtime.Start()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutdownErr := runtime.Shutdown(ctx); shutdownErr != nil {
			t.Errorf("shutdown live contract runtime: %v", shutdownErr)
			return
		}
		// Shutdown waits for go-zero listeners. The serving goroutine also
		// waits on their process-wide WaitGroup before it can return. Join
		// it here so the next test can safely register another server.
		select {
		case serveErr := <-serveErrors:
			if serveErr != nil {
				t.Errorf("live contract server exited: %v", serveErr)
			}
		case <-ctx.Done():
			t.Errorf("wait for live contract server: %v", ctx.Err())
		}
	})

	baseURL := "http://" + address
	waitForLiveRuntime(t, baseURL+"/healthz")
	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("health request did not reach runtime adapter")
	}

	routes := httpgen.Routes(httpgen.ScopeGateway, adapter)
	seen := make(map[string]bool, len(routes))
	client := &http.Client{Timeout: 5 * time.Second}
	for _, route := range routes {
		path := materializeRoute(route.Path)
		request, requestErr := http.NewRequest(route.Method, baseURL+path+contractQuery(), bytes.NewReader(contractBody(route.Path)))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		request.Header.Set("Content-Type", "application/json")
		response, requestErr := client.Do(request)
		if requestErr != nil {
			t.Fatalf("%s %s: %v", route.Method, route.Path, requestErr)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("%s %s live status=%d, want 204", route.Method, route.Path, response.StatusCode)
		}
		select {
		case call := <-reached:
			seen[call] = true
		case <-time.After(time.Second):
			t.Fatalf("%s %s did not reach generated Handler -> Logic -> runtime", route.Method, route.Path)
		}
	}
	if len(seen) != 49 {
		t.Fatalf("unique live runtime calls=%d, want 49", len(seen))
	}
	trailingRequest, err := http.NewRequest(http.MethodPost, baseURL+"/api/group/", bytes.NewReader(contractBody("/api/group")))
	if err != nil {
		t.Fatal(err)
	}
	trailingRequest.Header.Set("Content-Type", "application/json")
	trailingResponse, err := client.Do(trailingRequest)
	if err != nil {
		t.Fatal(err)
	}
	_ = trailingResponse.Body.Close()
	if trailingResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("compatible POST /api/group/ status=%d, want 204", trailingResponse.StatusCode)
	}
	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("compatible trailing-slash request did not reach canonical group handler")
	}
	select {
	case serveErr := <-serveErrors:
		t.Fatalf("live runtime stopped early: %v", serveErr)
	default:
	}
}

func waitForLiveRuntime(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(url)
		if err == nil {
			_ = response.Body.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("live contract runtime did not start at %s", url)
}

func materializeRoute(path string) string {
	parts := strings.Split(path, "/")
	for index, part := range parts {
		if strings.HasPrefix(part, ":") {
			parts[index] = "1"
		}
	}
	return strings.Join(parts, "/")
}

func contractQuery() string {
	return "?account=a%40example.test&purpose=register&fileName=avatar.png&fileSize=10&pageNum=1&pageSize=20&keyword=a&redPacketId=1&userId=1&sessionId=1"
}

func contractBody(path string) []byte {
	switch path {
	case "/api/user/chat/favorite":
		return []byte(`{"sessionId":"726913028331520001","messageId":"726913028331520002","saved":false}`)
	case "/api/user/chat/announcement":
		return []byte(`{"sessionId":"726913028331520001","revision":0,"text":""}`)
	case "/api/user/chat/revise":
		return []byte(`{"sessionId":"726913028331520001","messageId":"726913028331520002","action":"recall","revision":0}`)
	}
	if strings.HasPrefix(path, "/api/user/chat/") {
		return nil
	}
	values := map[string]any{
		"account": "a@example.test", "password": "Password123!", "confirmPassword": "Password123!",
		"code": "123416", "nickname": "relay", "refreshToken": "refresh", "userId": int64(1),
		"uri": "avatars/1.png", "msg": "hello", "receiveuserIds": []string{"2"}, "creatorId": int64(1),
		"memberIds": []int64{2}, "sessionId": int64(1), "inviterId": int64(1), "inviteeIds": []int64{2},
		"operatorId": int64(1), "lastAckMessageId": int64(1), "time": "2026-07-22T01:02:03Z",
		"notificationIds": []int64{1}, "senderId": int64(1), "sessionType": int32(0), "receiverId": int64(2),
		"clientMessageId": "contract-1", "redPacketId": int64(1),
		"body": map[string]any{"redPacketType": 1, "totalAmount": "1.00", "totalCount": 1},
	}
	if path == "/api/group/kick" {
		values["sessionId"] = "1"
	}
	body, err := json.Marshal(values)
	if err != nil {
		panic(fmt.Sprintf("marshal contract fixture: %v", err))
	}
	return body
}

func TestChatControlSizeLimitBeforeGeneratedParser(t *testing.T) {
	for _, scope := range []httpgen.Scope{httpgen.ScopeGateway, httpgen.ScopeUser} {
		t.Run(string(scope), func(t *testing.T) {
			const path = "/api/user/chat/favorite"
			var reached bool
			adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			})
			for _, route := range httpgen.Routes(scope, adapter) {
				if route.Path != path {
					continue
				}
				body := string(contractBody(path))
				for _, padding := range []int{0, chatmsg.MaxCommand} {
					reached = false
					r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body+strings.Repeat(" ", padding)))
					r.ContentLength = -1
					r.TransferEncoding = []string{"chunked"}
					r.Header.Set("Content-Type", "application/json")
					w := httptest.NewRecorder()
					route.Handler(w, r)
					if padding == 0 && (!reached || w.Code != http.StatusNoContent) {
						t.Fatalf("valid request lost, status %d", w.Code)
					}
					if padding > 0 && (reached || w.Code != http.StatusRequestEntityTooLarge) {
						t.Fatalf("oversized request accepted, status %d", w.Code)
					}
				}
				return
			}
			t.Fatal("chat control route missing")
		})
	}
}
