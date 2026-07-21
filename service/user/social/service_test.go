package social

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
)

type fixedIDs struct{ next int64 }

func (g *fixedIDs) NextID() int64 { g.next++; return g.next }

type recordingCache struct {
	invalidations [][2]int64
	values        map[[2]int64]int64
}

func (c *recordingCache) Get(_ context.Context, userID, friendID int64) (int64, bool, error) {
	value, ok := c.values[[2]int64{userID, friendID}]
	return value, ok, nil
}
func (c *recordingCache) Set(_ context.Context, userID, friendID, status int64, _ time.Duration) error {
	if c.values == nil {
		c.values = make(map[[2]int64]int64)
	}
	c.values[[2]int64{userID, friendID}] = status
	return nil
}
func (c *recordingCache) Invalidate(_ context.Context, userID, friendID int64) error {
	c.invalidations = append(c.invalidations, [2]int64{userID, friendID})
	return nil
}

func TestBlockFriendInvalidatesBothDirections(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	cache := &recordingCache{}
	service, err := NewService(store, &fixedIDs{}, cache)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec("UPDATE friend").WithArgs(FriendBlocked, int64(10), int64(20), FriendNormal).WillReturnResult(sqlmock.NewResult(0, 1))
	if err = service.BlockFriend(context.Background(), 10, 10, 20); err != nil {
		t.Fatal(err)
	}
	if len(cache.invalidations) != 1 || cache.invalidations[0] != [2]int64{10, 20} {
		t.Fatalf("unexpected invalidations: %#v", cache.invalidations)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyIdentityCannotAuthorizeSocialMutation(t *testing.T) {
	store, _, cleanup := newMockStore(t)
	defer cleanup()
	service, err := NewService(store, &fixedIDs{}, &recordingCache{})
	if err != nil {
		t.Fatal(err)
	}
	err = service.DeleteFriend(context.Background(), 10, 11, 20)
	if !appcommon.IsCode(err, appcommon.ForbiddenError) {
		t.Fatalf("got %v, want forbidden", err)
	}
}

func TestValidateSingleMessageRejectsReceiverBlockAndCachesStatuses(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	cache := &recordingCache{}
	service, err := NewService(store, &fixedIDs{}, cache)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT user_id,nickname").WillReturnRows(sqlmock.NewRows([]string{"user_id", "nickname", "avatar", "email", "phone", "description", "gender", "state"}).AddRow(10, "a", nil, nil, nil, nil, 2, 0).AddRow(20, "b", nil, nil, nil, nil, 2, 0))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM single_session_pair").WithArgs(int64(10), int64(20), int64(300)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery("SELECT status FROM friend").WithArgs(int64(10), int64(20)).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(FriendNormal))
	mock.ExpectQuery("SELECT status FROM friend").WithArgs(int64(20), int64(10)).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(FriendBlocked))
	allowed, reason, code, err := service.ValidateSingleMessage(context.Background(), 10, 20, 300)
	if err != nil {
		t.Fatal(err)
	}
	if allowed || reason != "BLOCKED_BY_RECEIVER" || code != 91003 {
		t.Fatalf("got allowed=%v reason=%q code=%d", allowed, reason, code)
	}
	if len(cache.values) != 2 {
		t.Fatalf("friend statuses were not cached: %#v", cache.values)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
