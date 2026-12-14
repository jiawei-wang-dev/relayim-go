package contracts_test

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var (
	prefixPattern = regexp.MustCompile(`^\s*prefix:\s+([^ ]+)`)
	routePattern  = regexp.MustCompile(`^\s*(get|post|delete|put|patch)\s+([^ ]+)`)
)

func TestHTTPRoutesPreserveBaselineAndAddACK(t *testing.T) {
	routes := parseRoutes(t, repositoryPath(t, "api", "relayim.api"))
	if len(routes) != 49 {
		t.Fatalf("HTTP route count changed: got %d want 49", len(routes))
	}
	expected := []string{
		"POST /api/user/chat/upload", "GET /api/user/chat/file", "POST /api/user/chat/revise", "POST /api/user/chat/favorite",
		"POST /api/user/chat/announcement", "GET /api/user/chat/state", "GET /api/user/chat/library", "GET /api/user/chat/thread",
		"GET /api/user/sendCaptcha", "POST /api/user/loginPassword", "POST /api/user/loginCode",
		"POST /api/user/register", "POST /api/user/logout", "GET /api/user/getUserInfo",
		"POST /api/user/updatePassword", "GET /api/user/refresh/uri", "GET /api/user/uploadUrl",
		"POST /api/user/update/avatar", "GET /api/user/balance/:userId", "GET /api/user/balanceDetail/:userId",
		"POST /api/user/auth/refresh", "GET /api/contact/:userId/user/search",
		"GET /api/contact/:userId/friend", "POST /api/contact/:userId/friend/:receiveuserId",
		"GET /api/contact/:userId/apply", "GET /api/contact/:userId/applyCount",
		"DELETE /api/contact/:userId/friend/:receiveuserId", "POST /api/contact/:userId/block/:receiveuserId",
		"DELETE /api/contact/:userId/block/:receiveuserId", "POST /api/contact/:userId/application/:status",
		"GET /api/contact/:userId/friend/:friendId", "POST /api/group", "POST /api/group/invite",
		"POST /api/group/kick", "POST /api/group/exit", "GET /api/group/:sessionId/members",
		"GET /api/group/user/:userId", "GET /api/group/:sessionId/count", "GET /api/offline/data",
		"GET /api/offline/sessions", "GET /api/offline/read-window",
		"POST /api/offline/messages", "POST /api/offline/messages/ack", "POST /api/offline/historical/messages",
		"GET /api/offline/notification/:userId/unread", "GET /api/offline/notification/:userId/unread/count",
		"POST /api/offline/notification/:userId/read/:notificationId",
		"POST /api/offline/notification/:userId/read/batch", "POST /api/offline/notification/:userId/read/all",
	}
	sort.Strings(expected)
	if strings.Join(routes, "\n") != strings.Join(expected, "\n") {
		t.Fatalf("HTTP contract mismatch\ngot:\n%s\nwant:\n%s", strings.Join(routes, "\n"), strings.Join(expected, "\n"))
	}
	for _, route := range routes {
		if strings.Contains(strings.ToLower(route), "/api/ai") || strings.HasPrefix(route, "GET /from/") || route == "GET /test" {
			t.Fatalf("excluded AI route found: %s", route)
		}
	}
}

func TestUserRPCWireContract(t *testing.T) {
	service := pb.File_user_proto.Services().ByName("UserRpc")
	if service == nil {
		t.Fatal("UserRpc service is missing")
	}
	if service.FullName() != protoreflect.FullName("user.UserRpc") {
		t.Fatalf("wire service name changed: %s", service.FullName())
	}
	if service.Methods().Len() != 7 {
		t.Fatalf("RPC method count changed: got %d want 7", service.Methods().Len())
	}
	got := make([]string, 0, service.Methods().Len())
	for index := 0; index < service.Methods().Len(); index++ {
		got = append(got, string(service.Methods().Get(index).Name()))
	}
	want := []string{"GetGroupMemberIds", "GetUserInfo", "BatchGetUserInfos", "GetUserSessionRole", "ValidateSingleMessage", "ValidateGroupMessage", "ReserveMessageIdentity"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("RPC methods changed: got %v want %v", got, want)
	}
	for _, field := range []struct {
		message protoreflect.MessageDescriptor
		name    protoreflect.Name
		number  protoreflect.FieldNumber
	}{
		{(&pb.SessionIdReq{}).ProtoReflect().Descriptor(), "session_id", 1},
		{(&pb.GroupMemberIdsResp{}).ProtoReflect().Descriptor(), "user_ids", 1},
		{(&pb.UserIdReq{}).ProtoReflect().Descriptor(), "user_id", 1},
		{(&pb.UserInfoResp{}).ProtoReflect().Descriptor(), "user_id", 1},
		{(&pb.UserInfoResp{}).ProtoReflect().Descriptor(), "nickname", 2},
		{(&pb.UserInfoResp{}).ProtoReflect().Descriptor(), "avatar", 3},
		{(&pb.UserSessionRoleReq{}).ProtoReflect().Descriptor(), "session_id", 1},
		{(&pb.UserSessionRoleReq{}).ProtoReflect().Descriptor(), "user_id", 2},
		{(&pb.UserSessionRoleResp{}).ProtoReflect().Descriptor(), "role", 1},
		{(&pb.ValidateSingleMessageReq{}).ProtoReflect().Descriptor(), "sender_id", 1},
		{(&pb.ValidateSingleMessageReq{}).ProtoReflect().Descriptor(), "receiver_id", 2},
		{(&pb.ValidateSingleMessageReq{}).ProtoReflect().Descriptor(), "session_id", 3},
		{(&pb.ValidateGroupMessageReq{}).ProtoReflect().Descriptor(), "sender_id", 1},
		{(&pb.ValidateGroupMessageReq{}).ProtoReflect().Descriptor(), "session_id", 2},
		{(&pb.MessageValidateResp{}).ProtoReflect().Descriptor(), "allowed", 1},
		{(&pb.MessageValidateResp{}).ProtoReflect().Descriptor(), "reject_reason", 2},
		{(&pb.MessageValidateResp{}).ProtoReflect().Descriptor(), "error_code", 3},
		{(&pb.BatchGetUserInfosReq{}).ProtoReflect().Descriptor(), "user_ids", 1},
		{(&pb.BatchUserInfoItem{}).ProtoReflect().Descriptor(), "user_id", 1},
		{(&pb.BatchUserInfoItem{}).ProtoReflect().Descriptor(), "nickname", 2},
		{(&pb.BatchUserInfoItem{}).ProtoReflect().Descriptor(), "avatar", 3},
		{(&pb.BatchGetUserInfosResp{}).ProtoReflect().Descriptor(), "users", 1},
		{(&pb.ReserveMessageIdentityReq{}).ProtoReflect().Descriptor(), "proposed_event", 1},
		{(&pb.ReserveMessageIdentityResp{}).ProtoReflect().Descriptor(), "canonical_event", 1},
		{(&pb.ReserveMessageIdentityResp{}).ProtoReflect().Descriptor(), "stored", 2},
	} {
		assertFieldNumber(t, field.message, field.name, field.number)
	}
}

func parseRoutes(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	prefix := ""
	var routes []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if match := prefixPattern.FindStringSubmatch(line); match != nil {
			prefix = match[1]
			continue
		}
		if match := routePattern.FindStringSubmatch(line); match != nil {
			routes = append(routes, strings.ToUpper(match[1])+" "+prefix+match[2])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(routes)
	return routes
}

func assertFieldNumber(t *testing.T, message protoreflect.MessageDescriptor, field protoreflect.Name, number protoreflect.FieldNumber) {
	t.Helper()
	descriptor := message.Fields().ByName(field)
	if descriptor == nil || descriptor.Number() != number {
		t.Fatalf("field %s has number %v, want %v", field, descriptor, number)
	}
}

func repositoryPath(t *testing.T, elements ...string) string {
	t.Helper()
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve contract test path")
	}
	parts := append([]string{filepath.Dir(current), "..", ".."}, elements...)
	return filepath.Clean(filepath.Join(parts...))
}
