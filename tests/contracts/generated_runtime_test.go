package contracts_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen"
)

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
	if len(routes) != 43 {
		t.Fatalf("gateway generated route count = %d, want 43", len(routes))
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

func TestGeneratedRouteScopesHaveCanonicalOwnership(t *testing.T) {
	adapter := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, test := range []struct {
		scope httpgen.Scope
		want  int
	}{
		{httpgen.ScopeUser, 30},
		{httpgen.ScopeOffline, 9},
		{httpgen.ScopeRedPacket, 4},
		{httpgen.ScopeGateway, 43},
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
