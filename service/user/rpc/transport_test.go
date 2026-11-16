package rpc

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestUserRPCTransportRejectsAllUnsignedBusinessMethods(t *testing.T) {
	implementation, mock, cleanup := newTestServer(t)
	defer cleanup()
	signer, _ := auth.NewIdentitySigner(strings.Repeat("s", 32), time.Minute)
	server := grpc.NewServer(grpc.UnaryInterceptor(signer.UnaryServiceServer(AllowServiceRPC)))
	pb.RegisterUserRpcServer(server, implementation)
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	dial := func(interceptor grpc.UnaryClientInterceptor) pb.UserRpcClient {
		t.Helper()
		options := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() })}
		if interceptor != nil {
			options = append(options, grpc.WithUnaryInterceptor(interceptor))
		}
		conn, err := grpc.NewClient("passthrough:///test", options...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return pb.NewUserRpcClient(conn)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	unsigned := dial(nil)
	calls := []func() error{
		func() error { _, err := unsigned.GetGroupMemberIds(ctx, &pb.SessionIdReq{SessionId: 9}); return err },
		func() error { _, err := unsigned.GetUserInfo(ctx, &pb.UserIdReq{UserId: 1}); return err },
		func() error {
			_, err := unsigned.BatchGetUserInfos(ctx, &pb.BatchGetUserInfosReq{UserIds: []int64{1}})
			return err
		},
		func() error {
			_, err := unsigned.GetUserSessionRole(ctx, &pb.UserSessionRoleReq{UserId: 1, SessionId: 9})
			return err
		},
		func() error {
			_, err := unsigned.ValidateSingleMessage(ctx, &pb.ValidateSingleMessageReq{SenderId: 1, ReceiverId: 2, SessionId: 9})
			return err
		},
		func() error {
			_, err := unsigned.ValidateGroupMessage(ctx, &pb.ValidateGroupMessageReq{SenderId: 1, SessionId: 9})
			return err
		},
		func() error {
			_, err := unsigned.ReserveMessageIdentity(ctx, &pb.ReserveMessageIdentityReq{ProposedEvent: []byte("event")})
			return err
		},
	}
	for index, call := range calls {
		if err := call(); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("method %d: %v", index, err)
		}
	}
	client := dial(signer.UnaryServiceClient("redpacket"))
	mock.ExpectQuery("SELECT user_id,nickname").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"user_id", "nickname", "avatar", "email", "phone", "description", "gender", "state"}).AddRow(1, "one", nil, nil, nil, nil, 2, 0))
	if response, err := client.BatchGetUserInfos(ctx, &pb.BatchGetUserInfosReq{UserIds: []int64{1}}); err != nil || len(response.Users) != 1 {
		t.Fatalf("signed compatibility call: response=%v err=%v", response, err)
	}
	if _, err := client.GetGroupMemberIds(ctx, &pb.SessionIdReq{SessionId: 9}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("wrong role: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
