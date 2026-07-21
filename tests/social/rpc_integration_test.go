package social_test

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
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
	client := pb.NewUserRpcClient(conn)
	user, err := client.GetUserInfo(ctx, &pb.UserIdReq{UserId: userA})
	if err != nil || user.UserId != userA {
		t.Fatalf("GetUserInfo response=%v err=%v", user, err)
	}
	batch, err := client.BatchGetUserInfos(ctx, &pb.BatchGetUserInfosReq{UserIds: []int64{userB, userA, userB}})
	if err != nil || len(batch.Users) != 2 {
		t.Fatalf("BatchGetUserInfos response=%v err=%v", batch, err)
	}
	members, err := client.GetGroupMemberIds(ctx, &pb.SessionIdReq{SessionId: groupSession})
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
