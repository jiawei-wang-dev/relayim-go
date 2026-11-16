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
	if len(routes) != 45 {
		t.Fatalf("gateway generated route count = %d, want 45", len(routes))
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

func TestGeneratedRedPacketRoutesAcceptGatewayAuthoritativeIdentity(t *testing.T) {
	for _, test := range []struct {
		path string
		body string
	}{
		{path: "/api/chat/redPacket/send", body: `{"sessionId":726913028331520000,"sessionType":1,"clientMessageId":"contract-identity","body":{"redPacketType":0,"totalAmount":"0.02","totalCount":1}}`},
		{path: "/api/chat/redPacket/receive", body: `{"redPacketId":726913028331520001}`},
	} {
		t.Run(test.path, func(t *testing.T) {
			called := false
			adapter := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			})
			var target http.Handler
			for _, route := range httpgen.Routes(httpgen.ScopeRedPacket, adapter) {
				if route.Method == http.MethodPost && route.Path == test.path {
					target = route.Handler
					break
				}
			}
			if target == nil {
				t.Fatalf("generated route %s is missing", test.path)
			}
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			target.ServeHTTP(response, request)
			if !called {
				t.Fatalf("request without legacy identity hint did not reach runtime adapter: status=%d body=%s", response.Code, response.Body.String())
			}
		})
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
		{httpgen.ScopeUser, 30},
		{httpgen.ScopeOffline, 11},
		{httpgen.ScopeRedPacket, 4},
		{httpgen.ScopeGateway, 45},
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
	for _, command := range []string{"relayim-user-api", "relayim-offline", "relayim-redpacket", "relayim-gateway"} {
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

func TestAll45RoutesReachGeneratedHandlerLogicRuntimeOverHTTP(t *testing.T) {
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
	if len(seen) != 45 {
		t.Fatalf("unique live runtime calls=%d, want 45", len(seen))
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
	values := map[string]any{
		"account": "a@example.test", "password": "Password123!", "confirmPassword": "Password123!",
		"code": "123456", "nickname": "relay", "refreshToken": "refresh", "userId": int64(1),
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
