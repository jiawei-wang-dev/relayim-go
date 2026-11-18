package social_test

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func TestPhase4UserRPCIntegration(t *testing.T) {
	address := os.Getenv("RELAYIM_TEST_USER_RPC_ADDR")
	if address == "" {
		t.Skip("RELAYIM_TEST_USER_RPC_ADDR is not set")
	}
	userA := requiredID(t, "RELAYIM_TEST_USER_A_ID")
	userB := requiredID(t, "RELAYIM_TEST_USER_B_ID")
	singleSession := requiredID(t, "RELAYIM_TEST_SINGLE_SESSION_ID")
	groupSession := requiredID(t, "RELAYIM_TEST_GROUP_SESSION_ID")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := pb.NewUserRpcClient(conn).GetUserInfo(ctx, &pb.UserIdReq{UserId: userA}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned RPC must be denied: %v", err)
	}
	signer, err := auth.NewIdentitySigner(os.Getenv("RELAYIM_INTERNAL_IDENTITY_SECRET"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	newClient := func(service string) pb.UserRpcClient {
		t.Helper()
		connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(signer.UnaryServiceClient(service)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		return pb.NewUserRpcClient(connection)
	}
	client := newClient("realtime")
	user, err := client.GetUserInfo(ctx, &pb.UserIdReq{UserId: userA})
	if err != nil || user.UserId != userA {
		t.Fatalf("GetUserInfo response=%v err=%v", user, err)
	}
	_, err = newClient("redpacket").BatchGetUserInfos(ctx, &pb.BatchGetUserInfosReq{UserIds: []int64{userB, userA, userB}})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("retired RedPacket service authorization: %v", err)
	}
	members, err := newClient("message-worker").GetGroupMemberIds(ctx, &pb.SessionIdReq{SessionId: groupSession})
	if err != nil || len(members.UserIds) != 2 {
		t.Fatalf("GetGroupMemberIds response=%v err=%v", members, err)
	}
	role, err := client.GetUserSessionRole(ctx, &pb.UserSessionRoleReq{SessionId: groupSession, UserId: userA})
	if err != nil || role.Role != 0 {
		t.Fatalf("GetUserSessionRole response=%v err=%v", role, err)
	}
	single, err := client.ValidateSingleMessage(ctx, &pb.ValidateSingleMessageReq{SenderId: userA, ReceiverId: userB, SessionId: singleSession})
	if err != nil || !single.Allowed {
		t.Fatalf("ValidateSingleMessage response=%v err=%v", single, err)
	}
	group, err := client.ValidateGroupMessage(ctx, &pb.ValidateGroupMessageReq{SenderId: userB, SessionId: groupSession})
	if err != nil || !group.Allowed {
		t.Fatalf("ValidateGroupMessage response=%v err=%v", group, err)
	}
}

func requiredID(t *testing.T, name string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || value <= 0 {
		t.Fatalf("%s must be a positive integer", name)
	}
	return value
}
