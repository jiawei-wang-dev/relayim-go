package social

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFriendSearchEscapesLiteralWildcards(t *testing.T) {
	for input, want := range map[string]string{"plain": "plain", `_%!\name`: `!_!%!!\name`} {
		if got := escapeLike(input); got != want {
			t.Fatalf("escapeLike(%q)=%q want %q", input, got, want)
		}
	}
}

func TestAcceptFriendCommitsWholeAggregateInOneTransaction(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	mock.ExpectBegin()
	expectAccept(t, mock, 10, 20, 300, 301, nil)
	mock.ExpectCommit()

	ids := []int64{300, 301}
	next := func() int64 { value := ids[0]; ids = ids[1:]; return value }
	decisions, err := store.DecideApplications(context.Background(), 10, []int64{20}, ApplicationAccepted, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 1 || decisions[0].SenderID != 20 || decisions[0].SessionID != 300 {
		t.Fatalf("unexpected decisions: %#v", decisions)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptFriendRollsBackEveryWriteOnFailure(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	want := errors.New("second directed friend insert failed")
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE apply_friend").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM user").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectExec("INSERT INTO friend").WithArgs(int64(10), int64(20), FriendNormal).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO friend").WithArgs(int64(20), int64(10), FriendNormal).WillReturnError(want)
	mock.ExpectRollback()

	_, err := store.DecideApplications(context.Background(), 10, []int64{20}, ApplicationAccepted, func() int64 { return 300 })
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptedApplicationIsIdempotentAndReusesDatabasePair(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE apply_friend").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT status FROM apply_friend").WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(ApplicationAccepted))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM user").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectExec("INSERT INTO friend").WithArgs(int64(10), int64(20), FriendNormal).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO friend").WithArgs(int64(20), int64(10), FriendNormal).WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectExec("INSERT INTO session").WithArgs(int64(999), SessionSingle, StatusActive).WillReturnResult(sqlmock.NewResult(999, 1))
	mock.ExpectExec("INSERT INTO single_session_pair").WithArgs(int64(10), int64(20), int64(999)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT session_id FROM single_session_pair").WithArgs(int64(10), int64(20)).WillReturnRows(sqlmock.NewRows([]string{"session_id"}).AddRow(300))
	mock.ExpectExec("DELETE FROM session").WithArgs(int64(999)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_session").WithArgs(int64(10), int64(300), RoleMember, StatusActive).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_session").WithArgs(int64(20), int64(300), RoleMember, StatusActive).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO system_notification").WithArgs(int64(1000), "social.friend.accepted.10.20", int64(20), 1, int64(300), int64(10)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO outbox_event").WithArgs(int64(1000), "social.friend.accepted.10.20", int64(1000), "social.friend.accepted.10.20", int64(20), int64(300), int64(10)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	ids := []int64{999, 1000}
	decisions, err := store.DecideApplications(context.Background(), 10, []int64{20}, ApplicationAccepted, func() int64 { value := ids[0]; ids = ids[1:]; return value })
	if err != nil {
		t.Fatal(err)
	}
	if decisions[0].SessionID != 300 {
		t.Fatalf("session %d, want existing 300", decisions[0].SessionID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListUserGroupsUsesOneBatchQuery(t *testing.T) {
	store, mock, cleanup := newMockStore(t)
	defer cleanup()
	mock.ExpectQuery("SELECT s.session_id").WithArgs(SessionGroup, int64(10), 20, 0).WillReturnRows(sqlmock.NewRows([]string{"session_id", "name", "avatar", "role", "member_count"}).AddRow(100, "group", "", RoleOwner, 3))
	groups, err := store.ListUserGroups(context.Background(), 10, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].MemberCount != 3 {
		t.Fatalf("unexpected groups: %#v", groups)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectAccept(t *testing.T, mock sqlmock.Sqlmock, receiverID, senderID, sessionID, notificationID int64, failure error) {
	t.Helper()
	mock.ExpectExec("UPDATE apply_friend").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM user").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectExec("INSERT INTO friend").WithArgs(receiverID, senderID, FriendNormal).WillReturnResult(sqlmock.NewResult(1, 1))
	second := mock.ExpectExec("INSERT INTO friend").WithArgs(senderID, receiverID, FriendNormal)
	if failure != nil {
		second.WillReturnError(failure)
		return
	}
	second.WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectExec("INSERT INTO session").WithArgs(sessionID, SessionSingle, StatusActive).WillReturnResult(sqlmock.NewResult(sessionID, 1))
	low, high := orderedPair(receiverID, senderID)
	mock.ExpectExec("INSERT INTO single_session_pair").WithArgs(low, high, sessionID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT session_id FROM single_session_pair").WithArgs(low, high).WillReturnRows(sqlmock.NewRows([]string{"session_id"}).AddRow(sessionID))
	mock.ExpectExec("INSERT INTO user_session").WithArgs(receiverID, sessionID, RoleMember, StatusActive).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_session").WithArgs(senderID, sessionID, RoleMember, StatusActive).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO system_notification").WithArgs(notificationID, "social.friend.accepted.10.20", senderID, 1, sessionID, receiverID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO outbox_event").WithArgs(notificationID, "social.friend.accepted.10.20", notificationID, "social.friend.accepted.10.20", senderID, sessionID, receiverID).WillReturnResult(sqlmock.NewResult(0, 1))
}

func newMockStore(t *testing.T) (*Store, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewSocialStore(sqlx.NewSqlConnFromDB(db))
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return store, mock, func() { _ = db.Close() }
}
