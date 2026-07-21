package rpc

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type testIDs struct{}

func (testIDs) NextID() int64 { return 1 }

type testCache struct{}

func (testCache) Get(context.Context, int64, int64) (int64, bool, error)        { return 0, false, nil }
func (testCache) Set(context.Context, int64, int64, int64, time.Duration) error { return nil }
func (testCache) Invalidate(context.Context, int64, int64) error                { return nil }

func TestBatchGetUserInfosUsesOneQueryAndStableOrder(t *testing.T) {
	server, mock, cleanup := newTestServer(t)
	defer cleanup()
	mock.ExpectQuery("SELECT user_id,nickname").WithArgs(int64(2), int64(5)).WillReturnRows(sqlmock.NewRows([]string{"user_id", "nickname", "avatar", "email", "phone", "description", "gender", "state"}).AddRow(2, "two", "a", nil, nil, nil, 2, 0).AddRow(5, "five", "b", nil, nil, nil, 2, 0))
	response, err := server.BatchGetUserInfos(context.Background(), &pb.BatchGetUserInfosReq{UserIds: []int64{5, 2, 5}})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Users) != 2 || response.Users[0].UserId != 2 || response.Users[1].UserId != 5 {
		t.Fatalf("unexpected response: %#v", response.Users)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSingleMessageRejectsInvalidIdentity(t *testing.T) {
	server, _, cleanup := newTestServer(t)
	defer cleanup()
	_, err := server.ValidateSingleMessage(context.Background(), &pb.ValidateSingleMessageReq{SenderId: 10, ReceiverId: 10, SessionId: 1})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("got %v, want InvalidArgument", err)
	}
}

func newTestServer(t *testing.T) (*Server, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := social.NewSocialStore(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	service, err := social.NewService(store, testIDs{}, testCache{})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	server, err := NewServer(service)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return server, mock, func() { _ = db.Close() }
}
