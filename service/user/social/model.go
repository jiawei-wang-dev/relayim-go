package social

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/txctx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

const (
	ApplicationUnread   int64 = 0
	ApplicationAccepted int64 = 1
	ApplicationRejected int64 = 2
	ApplicationRead     int64 = 3

	FriendNormal  int64 = 0
	FriendBlocked int64 = 1
	FriendDeleted int64 = 2

	SessionSingle int64 = 0
	SessionGroup  int64 = 1

	RoleOwner  int64 = 0
	RoleAdmin  int64 = 1
	RoleMember int64 = 2

	StatusActive   int64 = 0
	StatusInactive int64 = 1
)

var (
	ErrInvalidSocialInput = errors.New("invalid social input")
	ErrSocialNotFound     = errors.New("social resource not found")
	ErrSocialConflict     = errors.New("social resource conflict")
	ErrSocialForbidden    = errors.New("social operation forbidden")
)

type Profile struct {
	UserID      int64          `db:"user_id" json:"userId"`
	Nickname    string         `db:"nickname" json:"nickname"`
	Avatar      sql.NullString `db:"avatar" json:"-"`
	Email       sql.NullString `db:"email" json:"-"`
	Phone       sql.NullString `db:"phone" json:"-"`
	Description sql.NullString `db:"description" json:"-"`
	Gender      int64          `db:"gender" json:"gender"`
	State       int64          `db:"state" json:"-"`
}

type FriendView struct {
	Profile
	SessionID int64 `db:"session_id" json:"sessionId"`
	Status    int64 `db:"friend_status" json:"status"`
}

type ApplicationView struct {
	ApplicationID int64     `db:"apply_friend_id" json:"applicationId"`
	SenderID      int64     `db:"sender_id" json:"senderId"`
	Message       string    `db:"message" json:"message"`
	Status        int64     `db:"status" json:"status"`
	Nickname      string    `db:"nickname" json:"nickname"`
	Avatar        string    `db:"avatar" json:"avatar"`
	UpdatedTime   time.Time `db:"updated_time" json:"-"`
}

type GroupMember struct {
	Profile
	Role int64 `db:"role" json:"role"`
}

type GroupView struct {
	SessionID   int64  `db:"session_id" json:"sessionId"`
	Name        string `db:"name" json:"name"`
	Avatar      string `db:"avatar" json:"avatar"`
	Role        int64  `db:"role" json:"role"`
	MemberCount int64  `db:"member_count" json:"memberCount"`
}

type Decision struct {
	SenderID  int64 `json:"senderId"`
	SessionID int64 `json:"sessionId,omitempty"`
}

type Store struct{ conn sqlx.SqlConn }

func NewSocialStore(conn sqlx.SqlConn) (*Store, error) {
	if conn == nil {
		return nil, errors.New("social model connection is nil")
	}
	return &Store{conn: conn}, nil
}

func (s *Store) executor(ctx context.Context) sqlx.Session {
	if session := txctx.GetSession(ctx); session != nil {
		return session
	}
	return s.conn
}

func (s *Store) FindProfile(ctx context.Context, userID int64) (Profile, error) {
	var profile Profile
	err := s.executor(ctx).QueryRowCtx(ctx, &profile, `SELECT user_id,nickname,avatar,email,phone,description,gender,state FROM user WHERE user_id=? AND is_delete=0 LIMIT 1`, userID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return Profile{}, ErrSocialNotFound
	}
	return profile, err
}

func (s *Store) SearchProfile(ctx context.Context, actorID int64, keyword string) (FriendView, error) {
	var view FriendView
	err := s.executor(ctx).QueryRowCtx(ctx, &view, `
SELECT u.user_id,u.nickname,u.avatar,u.email,u.phone,u.description,u.gender,u.state,
       COALESCE(f.status,-1) AS friend_status,COALESCE(sp.session_id,0) AS session_id
FROM user u
LEFT JOIN friend f ON f.user_id=? AND f.friend_id=u.user_id
LEFT JOIN single_session_pair sp ON sp.user_low_id=LEAST(?,u.user_id) AND sp.user_high_id=GREATEST(?,u.user_id)
WHERE u.is_delete=0 AND (u.email=? OR u.phone=?) LIMIT 1`, actorID, actorID, actorID, keyword, keyword)
	if errors.Is(err, sqlx.ErrNotFound) {
		return FriendView{}, ErrSocialNotFound
	}
	return view, err
}

func (s *Store) FindFriendView(ctx context.Context, actorID, userID int64) (FriendView, error) {
	var view FriendView
	err := s.executor(ctx).QueryRowCtx(ctx, &view, `
SELECT u.user_id,u.nickname,u.avatar,u.email,u.phone,u.description,u.gender,u.state,
       COALESCE(f.status,-1) AS friend_status,COALESCE(sp.session_id,0) AS session_id
FROM user u
LEFT JOIN friend f ON f.user_id=? AND f.friend_id=u.user_id
LEFT JOIN single_session_pair sp ON sp.user_low_id=LEAST(?,u.user_id) AND sp.user_high_id=GREATEST(?,u.user_id)
WHERE u.user_id=? AND u.is_delete=0 LIMIT 1`, actorID, actorID, actorID, userID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return FriendView{}, ErrSocialNotFound
	}
	return view, err
}

func (s *Store) ListFriends(ctx context.Context, userID int64, keyword string, offset, limit int) ([]FriendView, error) {
	like := "%" + escapeLike(strings.TrimSpace(keyword)) + "%"
	var rows []FriendView
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `
SELECT u.user_id,u.nickname,u.avatar,u.email,u.phone,u.description,u.gender,u.state,
       f.status AS friend_status,COALESCE(sp.session_id,0) AS session_id
FROM friend f
JOIN user u ON u.user_id=f.friend_id AND u.is_delete=0
LEFT JOIN single_session_pair sp ON sp.user_low_id=LEAST(f.user_id,f.friend_id) AND sp.user_high_id=GREATEST(f.user_id,f.friend_id)
WHERE f.user_id=? AND f.status<>? AND (?='' OR u.nickname LIKE ? ESCAPE '\\\\' OR u.phone LIKE ? ESCAPE '\\\\' OR CAST(u.user_id AS CHAR) LIKE ? ESCAPE '\\\\')
ORDER BY f.updated_time DESC,f.friend_id
LIMIT ? OFFSET ?`, userID, FriendDeleted, keyword, like, like, like, limit, offset)
	return rows, err
}

func (s *Store) UpsertApplication(ctx context.Context, applicationID, senderID, receiverID int64, message string) error {
	if senderID <= 0 || receiverID <= 0 || senderID == receiverID {
		return ErrInvalidSocialInput
	}
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		if err := s.requireActiveUsers(tx, []int64{senderID, receiverID}); err != nil {
			return err
		}
		var status int64
		err := s.executor(tx).QueryRowCtx(tx, &status, `SELECT status FROM friend WHERE user_id=? AND friend_id=? LIMIT 1`, senderID, receiverID)
		if err == nil && status != FriendDeleted {
			return ErrSocialConflict
		}
		if err != nil && !errors.Is(err, sqlx.ErrNotFound) {
			return err
		}
		_, err = s.executor(tx).ExecCtx(tx, `
INSERT INTO apply_friend(apply_friend_id,sender_id,receiver_id,message,status,created_time,updated_time)
VALUES(?,?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE message=VALUES(message),status=0,updated_time=UTC_TIMESTAMP(3)`,

			applicationID, senderID, receiverID, message, ApplicationUnread)
		return err
	})
}

func (s *Store) ListApplications(ctx context.Context, receiverID int64, offset, limit int) ([]ApplicationView, error) {
	var rows []ApplicationView
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `
SELECT a.apply_friend_id,a.sender_id,a.message,a.status,u.nickname,COALESCE(u.avatar,'') AS avatar,a.updated_time
FROM apply_friend a JOIN user u ON u.user_id=a.sender_id AND u.is_delete=0
WHERE a.receiver_id=? ORDER BY a.updated_time DESC,a.apply_friend_id DESC LIMIT ? OFFSET ?`, receiverID, limit, offset)
	return rows, err
}

func (s *Store) CountUnreadApplications(ctx context.Context, receiverID int64) (int64, error) {
	var count int64
	err := s.executor(ctx).QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM apply_friend WHERE receiver_id=? AND status=?`, receiverID, ApplicationUnread)
	return count, err
}

func (s *Store) DecideApplications(ctx context.Context, receiverID int64, senderIDs []int64, status int64, nextID func() int64) ([]Decision, error) {
	if receiverID <= 0 || len(senderIDs) == 0 || nextID == nil || (status != ApplicationAccepted && status != ApplicationRejected && status != ApplicationRead) {
		return nil, ErrInvalidSocialInput
	}
	senderIDs = uniquePositive(senderIDs)
	if len(senderIDs) == 0 {
		return nil, ErrInvalidSocialInput
	}
	decisions := make([]Decision, 0, len(senderIDs))
	err := txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		for _, senderID := range senderIDs {
			decision, err := s.decideOne(tx, receiverID, senderID, status, nextID)
			if err != nil {
				return err
			}
			decisions = append(decisions, decision)
		}
		return nil
	})
	return decisions, err
}

func (s *Store) decideOne(ctx context.Context, receiverID, senderID, status int64, nextID func() int64) (Decision, error) {
	result, err := s.executor(ctx).ExecCtx(ctx, `UPDATE apply_friend SET status=?,updated_time=UTC_TIMESTAMP(3) WHERE sender_id=? AND receiver_id=? AND status IN (?,?)`, status, senderID, receiverID, ApplicationUnread, ApplicationRead)
	if err != nil {
		return Decision{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Decision{}, err
	}
	if affected == 0 {
		var existing int64
		if err = s.executor(ctx).QueryRowCtx(ctx, &existing, `SELECT status FROM apply_friend WHERE sender_id=? AND receiver_id=? FOR UPDATE`, senderID, receiverID); err != nil {
			if errors.Is(err, sqlx.ErrNotFound) {
				return Decision{}, ErrSocialNotFound
			}
			return Decision{}, err
		}
		if existing != status {
			return Decision{}, ErrSocialConflict
		}
	}
	decision := Decision{SenderID: senderID}
	if status != ApplicationAccepted {
		return decision, nil
	}
	if err = s.requireActiveUsers(ctx, []int64{receiverID, senderID}); err != nil {
		return Decision{}, err
	}
	for _, pair := range [][2]int64{{receiverID, senderID}, {senderID, receiverID}} {
		if _, err = s.executor(ctx).ExecCtx(ctx, `INSERT INTO friend(user_id,friend_id,status,created_time,updated_time) VALUES(?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE status=VALUES(status),updated_time=UTC_TIMESTAMP(3)`, pair[0], pair[1], FriendNormal); err != nil {
			return Decision{}, err
		}
	}
	sessionID, err := s.ensureSingleSession(ctx, receiverID, senderID, nextID())
	if err != nil {
		return Decision{}, err
	}
	decision.SessionID = sessionID
	for _, userID := range []int64{receiverID, senderID} {
		if _, err = s.executor(ctx).ExecCtx(ctx, `INSERT INTO user_session(user_id,session_id,role,status,last_ack_message_id,created_time,updated_time) VALUES(?,?,?,?,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE role=VALUES(role),status=0,updated_time=UTC_TIMESTAMP(3)`, userID, sessionID, RoleMember, StatusActive); err != nil {
			return Decision{}, err
		}
	}
	notificationID := nextID()
	messageID := fmt.Sprintf("social.friend.accepted.%d.%d", receiverID, senderID)
	if _, err = s.executor(ctx).ExecCtx(ctx, `
INSERT INTO system_notification(id,message_id,receiver_id,type,content,is_read,created_time,updated_time)
VALUES(?,?,?,?,JSON_OBJECT('sessionId',?,'friendId',?),0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE message_id=message_id`, notificationID, messageID, senderID, 1, sessionID, receiverID); err != nil {
		return Decision{}, err
	}
	if _, err = s.executor(ctx).ExecCtx(ctx, `
INSERT INTO outbox_event(event_id,aggregate_type,aggregate_id,event_type,event_version,payload,status,retry_count,next_retry_at,created_time,updated_time)
VALUES(?,'notification',?,'relayim.notification.created',1,
       JSON_OBJECT('notificationId',?,'messageId',?,'receiverId',?,'type',1,
                   'content',JSON_OBJECT('sessionId',?,'friendId',?)),0,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
ON DUPLICATE KEY UPDATE event_id=event_id`, notificationID, messageID, notificationID, messageID, senderID, sessionID, receiverID); err != nil {
		return Decision{}, err
	}
	return decision, nil
}

func (s *Store) ensureSingleSession(ctx context.Context, userA, userB, candidateID int64) (int64, error) {
	low, high := orderedPair(userA, userB)
	if _, err := s.executor(ctx).ExecCtx(ctx, `INSERT INTO session(session_id,name,type,status,created_time,updated_time) VALUES(?,'',?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`, candidateID, SessionSingle, StatusActive); err != nil {
		return 0, err
	}
	if _, err := s.executor(ctx).ExecCtx(ctx, `INSERT INTO single_session_pair(user_low_id,user_high_id,session_id,created_time) VALUES(?,?,?,UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE session_id=session_id`, low, high, candidateID); err != nil {
		return 0, err
	}
	var actual int64
	if err := s.executor(ctx).QueryRowCtx(ctx, &actual, `SELECT session_id FROM single_session_pair WHERE user_low_id=? AND user_high_id=? FOR UPDATE`, low, high); err != nil {
		return 0, err
	}
	if actual != candidateID {
		if _, err := s.executor(ctx).ExecCtx(ctx, `DELETE FROM session WHERE session_id=?`, candidateID); err != nil {
			return 0, err
		}
	}
	return actual, nil
}

func (s *Store) DeleteFriend(ctx context.Context, userID, friendID int64) error {
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		low, high := orderedPair(userID, friendID)
		var sessionID int64
		err := s.executor(tx).QueryRowCtx(tx, &sessionID, `SELECT session_id FROM single_session_pair WHERE user_low_id=? AND user_high_id=? FOR UPDATE`, low, high)
		if err != nil && !errors.Is(err, sqlx.ErrNotFound) {
			return err
		}
		for _, pair := range [][2]int64{{userID, friendID}, {friendID, userID}} {
			if _, err = s.executor(tx).ExecCtx(tx, `UPDATE friend SET status=?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND friend_id=?`, FriendDeleted, pair[0], pair[1]); err != nil {
				return err
			}
		}
		if sessionID != 0 {
			if _, err = s.executor(tx).ExecCtx(tx, `UPDATE user_session SET status=?,updated_time=UTC_TIMESTAMP(3) WHERE session_id=?`, StatusInactive, sessionID); err != nil {
				return err
			}
			if _, err = s.executor(tx).ExecCtx(tx, `UPDATE session SET status=?,updated_time=UTC_TIMESTAMP(3) WHERE session_id=?`, StatusInactive, sessionID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) SetFriendStatus(ctx context.Context, userID, friendID, from, to int64) error {
	result, err := s.executor(ctx).ExecCtx(ctx, `UPDATE friend SET status=?,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND friend_id=? AND status=?`, to, userID, friendID, from)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrSocialConflict
	}
	return nil
}

func (s *Store) CreateGroup(ctx context.Context, sessionID, creatorID int64, memberIDs []int64, name string) error {
	memberIDs = uniquePositive(append(memberIDs, creatorID))
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		if err := s.requireActiveUsers(tx, memberIDs); err != nil {
			return err
		}
		if _, err := s.executor(tx).ExecCtx(tx, `INSERT INTO session(session_id,name,type,status,created_time,updated_time) VALUES(?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`, sessionID, name, SessionGroup, StatusActive); err != nil {
			return err
		}
		for _, userID := range memberIDs {
			role := RoleMember
			if userID == creatorID {
				role = RoleOwner
			}
			if _, err := s.executor(tx).ExecCtx(tx, `INSERT INTO user_session(user_id,session_id,role,status,last_ack_message_id,created_time,updated_time) VALUES(?,?,?,?,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`, userID, sessionID, role, StatusActive); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) InviteMembers(ctx context.Context, sessionID, operatorID int64, inviteeIDs []int64) ([]int64, []int64, error) {
	inviteeIDs = uniquePositive(inviteeIDs)
	var success, failed []int64
	err := txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		role, err := s.lockOperator(tx, sessionID, operatorID)
		if err != nil || role > RoleAdmin {
			if err != nil {
				return err
			}
			return ErrSocialForbidden
		}
		profiles, err := s.FindProfiles(tx, inviteeIDs)
		if err != nil {
			return err
		}
		active := make(map[int64]struct{}, len(profiles))
		for _, profile := range profiles {
			if profile.State == 0 {
				active[profile.UserID] = struct{}{}
			}
		}
		for _, userID := range inviteeIDs {
			if _, ok := active[userID]; !ok {
				failed = append(failed, userID)
				continue
			}
			if _, err = s.executor(tx).ExecCtx(tx, `INSERT INTO user_session(user_id,session_id,role,status,last_ack_message_id,created_time,updated_time) VALUES(?,?,?,?,0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE role=VALUES(role),status=0,updated_time=UTC_TIMESTAMP(3)`, userID, sessionID, RoleMember, StatusActive); err != nil {
				return err
			}
			success = append(success, userID)
		}
		return nil
	})
	return success, failed, err
}

func (s *Store) KickMembers(ctx context.Context, sessionID, operatorID int64, memberIDs []int64) ([]int64, error) {
	memberIDs = uniquePositive(memberIDs)
	var kicked []int64
	err := txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		operatorRole, err := s.lockOperator(tx, sessionID, operatorID)
		if err != nil {
			return err
		}
		if operatorRole > RoleAdmin {
			return ErrSocialForbidden
		}
		for _, memberID := range memberIDs {
			var role int64
			err = s.executor(tx).QueryRowCtx(tx, &role, `SELECT role FROM user_session WHERE user_id=? AND session_id=? AND status=0 FOR UPDATE`, memberID, sessionID)
			if errors.Is(err, sqlx.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if role <= operatorRole {
				return ErrSocialForbidden
			}
			if _, err = s.executor(tx).ExecCtx(tx, `UPDATE user_session SET status=1,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND session_id=? AND status=0`, memberID, sessionID); err != nil {
				return err
			}
			kicked = append(kicked, memberID)
		}
		return nil
	})
	return kicked, err
}

func (s *Store) ExitGroup(ctx context.Context, sessionID, userID int64) error {
	return txctx.WithTransaction(ctx, s.conn, func(tx context.Context) error {
		role, err := s.lockOperator(tx, sessionID, userID)
		if err != nil {
			return err
		}
		var count int64
		if err = s.executor(tx).QueryRowCtx(tx, &count, `SELECT COUNT(*) FROM user_session WHERE session_id=? AND status=0`, sessionID); err != nil {
			return err
		}
		if role == RoleOwner && count > 1 {
			return ErrSocialForbidden
		}
		if _, err = s.executor(tx).ExecCtx(tx, `UPDATE user_session SET status=1,updated_time=UTC_TIMESTAMP(3) WHERE user_id=? AND session_id=? AND status=0`, userID, sessionID); err != nil {
			return err
		}
		if count == 1 {
			_, err = s.executor(tx).ExecCtx(tx, `UPDATE session SET status=1,updated_time=UTC_TIMESTAMP(3) WHERE session_id=? AND type=?`, sessionID, SessionGroup)
		}
		return err
	})
}

func (s *Store) ListGroupMembers(ctx context.Context, actorID, sessionID int64, offset, limit int) ([]GroupMember, error) {
	if _, err := s.FindRole(ctx, actorID, sessionID); err != nil {
		return nil, err
	}
	var rows []GroupMember
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `SELECT u.user_id,u.nickname,u.avatar,u.email,u.phone,u.description,u.gender,u.state,us.role FROM user_session us JOIN user u ON u.user_id=us.user_id AND u.is_delete=0 WHERE us.session_id=? AND us.status=0 ORDER BY us.role,u.user_id LIMIT ? OFFSET ?`, sessionID, limit, offset)
	return rows, err
}

func (s *Store) ListUserGroups(ctx context.Context, userID int64, offset, limit int) ([]GroupView, error) {
	var rows []GroupView
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `
SELECT s.session_id,s.name,COALESCE(s.avatar,'') AS avatar,mine.role,COUNT(members.user_id) AS member_count
FROM user_session mine JOIN session s ON s.session_id=mine.session_id AND s.type=? AND s.status=0
JOIN user_session members ON members.session_id=s.session_id AND members.status=0
WHERE mine.user_id=? AND mine.status=0
GROUP BY s.session_id,s.name,s.avatar,mine.role
ORDER BY s.updated_time DESC,s.session_id DESC LIMIT ? OFFSET ?`, SessionGroup, userID, limit, offset)
	return rows, err
}

func (s *Store) CountGroupMembers(ctx context.Context, actorID, sessionID int64) (int64, error) {
	if _, err := s.FindRole(ctx, actorID, sessionID); err != nil {
		return 0, err
	}
	var count int64
	err := s.executor(ctx).QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM user_session WHERE session_id=? AND status=0`, sessionID)
	return count, err
}

func (s *Store) FindMemberIDs(ctx context.Context, sessionID int64) ([]int64, error) {
	var rows []struct {
		UserID int64 `db:"user_id"`
	}
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, `SELECT user_id FROM user_session WHERE session_id=? AND status=0 ORDER BY user_id`, sessionID)
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	return ids, err
}

func (s *Store) FindProfiles(ctx context.Context, userIDs []int64) ([]Profile, error) {
	userIDs = uniquePositive(userIDs)
	if len(userIDs) == 0 {
		return []Profile{}, nil
	}
	query, args := makeInQuery(`SELECT user_id,nickname,avatar,email,phone,description,gender,state FROM user WHERE is_delete=0 AND user_id IN (%s) ORDER BY user_id`, userIDs)
	var rows []Profile
	err := s.executor(ctx).QueryRowsCtx(ctx, &rows, query, args...)
	return rows, err
}

func (s *Store) FindRole(ctx context.Context, userID, sessionID int64) (int64, error) {
	var role int64
	err := s.executor(ctx).QueryRowCtx(ctx, &role, `SELECT us.role FROM user_session us JOIN session s ON s.session_id=us.session_id WHERE us.user_id=? AND us.session_id=? AND us.status=0 AND s.status=0 LIMIT 1`, userID, sessionID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return 0, ErrSocialNotFound
	}
	return role, err
}

func (s *Store) FriendStatuses(ctx context.Context, senderID, receiverID, sessionID int64) (int64, int64, bool, error) {
	var row struct {
		SenderStatus   int64 `db:"sender_status"`
		ReceiverStatus int64 `db:"receiver_status"`
		SessionOK      int64 `db:"session_ok"`
	}
	err := s.executor(ctx).QueryRowCtx(ctx, &row, `
SELECT sf.status AS sender_status,rf.status AS receiver_status,
       EXISTS(SELECT 1 FROM single_session_pair sp JOIN session s ON s.session_id=sp.session_id AND s.status=0 WHERE sp.user_low_id=LEAST(?,?) AND sp.user_high_id=GREATEST(?,?) AND sp.session_id=?) AS session_ok
FROM friend sf JOIN friend rf ON rf.user_id=? AND rf.friend_id=?
WHERE sf.user_id=? AND sf.friend_id=? LIMIT 1`, senderID, receiverID, senderID, receiverID, sessionID, receiverID, senderID, senderID, receiverID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return 0, 0, false, ErrSocialNotFound
	}
	return row.SenderStatus, row.ReceiverStatus, row.SessionOK == 1, err
}

func (s *Store) SingleSessionExists(ctx context.Context, userA, userB, sessionID int64) (bool, error) {
	low, high := orderedPair(userA, userB)
	var count int64
	err := s.executor(ctx).QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM single_session_pair sp JOIN session s ON s.session_id=sp.session_id AND s.status=0 WHERE sp.user_low_id=? AND sp.user_high_id=? AND sp.session_id=?`, low, high, sessionID)
	return count == 1, err
}

func (s *Store) FriendStatus(ctx context.Context, userID, friendID int64) (int64, error) {
	var status int64
	err := s.executor(ctx).QueryRowCtx(ctx, &status, `SELECT status FROM friend WHERE user_id=? AND friend_id=? LIMIT 1`, userID, friendID)
	if errors.Is(err, sqlx.ErrNotFound) {
		return 0, ErrSocialNotFound
	}
	return status, err
}

func (s *Store) ValidateGroupMembership(ctx context.Context, senderID, sessionID int64) error {
	var count int64
	err := s.executor(ctx).QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM user u JOIN user_session us ON us.user_id=u.user_id AND us.status=0 JOIN session s ON s.session_id=us.session_id AND s.type=? AND s.status=0 WHERE u.user_id=? AND u.state=0 AND u.is_delete=0 AND us.session_id=?`, SessionGroup, senderID, sessionID)
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrSocialForbidden
	}
	return nil
}

func (s *Store) lockOperator(ctx context.Context, sessionID, userID int64) (int64, error) {
	var role int64
	err := s.executor(ctx).QueryRowCtx(ctx, &role, `SELECT us.role FROM user_session us JOIN session s ON s.session_id=us.session_id WHERE us.user_id=? AND us.session_id=? AND us.status=0 AND s.type=? AND s.status=0 FOR UPDATE`, userID, sessionID, SessionGroup)
	if errors.Is(err, sqlx.ErrNotFound) {
		return 0, ErrSocialForbidden
	}
	return role, err
}

func (s *Store) requireActiveUsers(ctx context.Context, userIDs []int64) error {
	ids := uniquePositive(userIDs)
	query, args := makeInQuery(`SELECT COUNT(*) FROM user WHERE is_delete=0 AND state=0 AND user_id IN (%s)`, ids)
	var count int64
	if err := s.executor(ctx).QueryRowCtx(ctx, &count, query, args...); err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return ErrSocialNotFound
	}
	return nil
}

func orderedPair(a, b int64) (int64, int64) {
	if a < b {
		return a, b
	}
	return b, a
}

func uniquePositive(values []int64) []int64 {
	seen := make(map[int64]struct{}, len(values))
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if value <= 0 {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func makeInQuery(template string, ids []int64) (string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for index, id := range ids {
		placeholders[index], args[index] = "?", id
	}
	return fmt.Sprintf(template, strings.Join(placeholders, ",")), args
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	return strings.ReplaceAll(value, `_`, `\_`)
}
