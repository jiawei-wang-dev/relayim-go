package social

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	appcommon "github.com/jiawei-wang-dev/relayim-go/common/common"
	redis "github.com/redis/go-redis/v9"
)

const friendStatusCacheTTL = 2 * time.Minute

type IDGenerator interface{ NextID() int64 }

type FriendStatusCache interface {
	Get(context.Context, int64, int64) (int64, bool, error)
	Set(context.Context, int64, int64, int64, time.Duration) error
	Invalidate(context.Context, int64, int64) error
}

type RedisFriendStatusCache struct {
	client    redis.UniversalClient
	namespace string
}

func NewRedisFriendStatusCache(client redis.UniversalClient, namespace string) (*RedisFriendStatusCache, error) {
	if client == nil || strings.TrimSpace(namespace) == "" {
		return nil, errors.New("friend status cache dependencies are required")
	}
	return &RedisFriendStatusCache{client: client, namespace: strings.Trim(namespace, ":")}, nil
}

func (c *RedisFriendStatusCache) key(userID, friendID int64) string {
	return fmt.Sprintf("%s:msg:validate:friend:status:%d:%d", c.namespace, userID, friendID)
}

func (c *RedisFriendStatusCache) Get(ctx context.Context, userID, friendID int64) (int64, bool, error) {
	value, err := c.client.Get(ctx, c.key(userID, friendID)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	status, err := strconv.ParseInt(value, 10, 64)
	return status, err == nil, err
}

func (c *RedisFriendStatusCache) Set(ctx context.Context, userID, friendID, status int64, ttl time.Duration) error {
	return c.client.Set(ctx, c.key(userID, friendID), strconv.FormatInt(status, 10), ttl).Err()
}

func (c *RedisFriendStatusCache) Invalidate(ctx context.Context, userID, friendID int64) error {
	return c.client.Del(ctx, c.key(userID, friendID), c.key(friendID, userID)).Err()
}

type Service struct {
	store *Store
	ids   IDGenerator
	cache FriendStatusCache
}

func NewService(store *Store, ids IDGenerator, cache FriendStatusCache) (*Service, error) {
	if store == nil || ids == nil || cache == nil {
		return nil, errors.New("initialize social service: store, ID generator, and cache are required")
	}
	return &Service{store: store, ids: ids, cache: cache}, nil
}

type Page[T any] struct {
	Items    []T  `json:"items"`
	PageNum  int  `json:"pageNum"`
	PageSize int  `json:"pageSize"`
	HasMore  bool `json:"hasMore"`
}

type FriendDTO struct {
	UserID    string `json:"userId"`
	Nickname  string `json:"nickname"`
	Avatar    string `json:"avatar"`
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
	Signature string `json:"signature"`
	Gender    int32  `json:"gender"`
	SessionID string `json:"sessionId,omitempty"`
	Status    int32  `json:"status"`
}

type GroupMemberDTO struct {
	UserID   string `json:"userId"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	Role     int32  `json:"role"`
}

type GroupDTO struct {
	SessionID   string `json:"sessionId"`
	Name        string `json:"name"`
	Avatar      string `json:"avatar"`
	Role        int32  `json:"role"`
	MemberCount int64  `json:"memberCount"`
}

type CreateGroupResult struct {
	SessionID    string `json:"sessionId"`
	SessionName  string `json:"sessionName"`
	SessionType  int64  `json:"sessionType"`
	CreatorID    string `json:"creatorId"`
	MembersCount int    `json:"membersCount"`
}

func (s *Service) SearchUser(ctx context.Context, actorID, pathUserID int64, keyword string) (FriendDTO, error) {
	if actorID != pathUserID {
		return FriendDTO{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	if actorID <= 0 || strings.TrimSpace(keyword) == "" {
		return FriendDTO{}, appcommon.NewError(appcommon.InvalidParameter)
	}
	view, err := s.store.SearchProfile(ctx, actorID, strings.ToLower(strings.TrimSpace(keyword)))
	if err != nil {
		return FriendDTO{}, mapSocialError(err)
	}
	if view.State != 0 {
		return FriendDTO{}, appcommon.NewError(appcommon.NotFoundError)
	}
	return friendDTO(view), nil
}

func (s *Service) Friends(ctx context.Context, actorID, pathUserID int64, pageNum, pageSize int, keyword string) (Page[FriendDTO], error) {
	if actorID != pathUserID {
		return Page[FriendDTO]{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	offset, limit, err := pageBounds(pageNum, pageSize)
	if err != nil {
		return Page[FriendDTO]{}, err
	}
	rows, err := s.store.ListFriends(ctx, actorID, keyword, offset, limit+1)
	if err != nil {
		return Page[FriendDTO]{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]FriendDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, friendDTO(row))
	}
	return Page[FriendDTO]{Items: items, PageNum: pageNum, PageSize: pageSize, HasMore: hasMore}, nil
}

func (s *Service) FriendDetail(ctx context.Context, actorID, pathUserID, friendID int64) (FriendDTO, error) {
	if actorID != pathUserID || friendID <= 0 {
		return FriendDTO{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	view, err := s.store.FindFriendView(ctx, actorID, friendID)
	if err != nil {
		return FriendDTO{}, mapSocialError(err)
	}
	return friendDTO(view), nil
}

func (s *Service) SendFriendRequest(ctx context.Context, actorID, pathUserID, receiverID int64, message string) error {
	if actorID != pathUserID || receiverID <= 0 || actorID == receiverID {
		return appcommon.NewError(appcommon.InvalidParameter)
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "请求添加好友"
	}
	if len([]rune(message)) > 255 {
		return appcommon.NewError(appcommon.InvalidParameter)
	}
	if err := s.store.UpsertApplication(ctx, s.ids.NextID(), actorID, receiverID, message); err != nil {
		return mapSocialError(err)
	}
	return nil
}

func (s *Service) Applications(ctx context.Context, actorID, pathUserID int64, pageNum, pageSize int) (Page[ApplicationView], error) {
	if actorID != pathUserID {
		return Page[ApplicationView]{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	offset, limit, err := pageBounds(pageNum, pageSize)
	if err != nil {
		return Page[ApplicationView]{}, err
	}
	rows, err := s.store.ListApplications(ctx, actorID, offset, limit+1)
	if err != nil {
		return Page[ApplicationView]{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return Page[ApplicationView]{Items: rows, PageNum: pageNum, PageSize: pageSize, HasMore: hasMore}, nil
}

func (s *Service) UnreadApplicationCount(ctx context.Context, actorID, pathUserID int64) (int64, error) {
	if actorID != pathUserID {
		return 0, appcommon.NewError(appcommon.ForbiddenError)
	}
	count, err := s.store.CountUnreadApplications(ctx, actorID)
	if err != nil {
		return 0, appcommon.WrapError(appcommon.SystemError, err)
	}
	return count, nil
}

func (s *Service) DecideApplications(ctx context.Context, actorID, pathUserID int64, senderIDs []int64, status int64) ([]Decision, error) {
	if actorID != pathUserID {
		return nil, appcommon.NewError(appcommon.ForbiddenError)
	}
	decisions, err := s.store.DecideApplications(ctx, actorID, senderIDs, status, s.ids.NextID)
	if err != nil {
		return nil, mapSocialError(err)
	}
	for _, senderID := range senderIDs {
		if err := s.cache.Invalidate(ctx, actorID, senderID); err != nil {
			return nil, appcommon.WrapError(appcommon.DependencyError, err)
		}
	}
	return decisions, nil
}

func (s *Service) DeleteFriend(ctx context.Context, actorID, pathUserID, friendID int64) error {
	if actorID != pathUserID {
		return appcommon.NewError(appcommon.ForbiddenError)
	}
	if err := s.store.DeleteFriend(ctx, actorID, friendID); err != nil {
		return mapSocialError(err)
	}
	return mapCacheError(s.cache.Invalidate(ctx, actorID, friendID))
}

func (s *Service) BlockFriend(ctx context.Context, actorID, pathUserID, friendID int64) error {
	if actorID != pathUserID {
		return appcommon.NewError(appcommon.ForbiddenError)
	}
	if err := s.store.SetFriendStatus(ctx, actorID, friendID, FriendNormal, FriendBlocked); err != nil {
		return mapSocialError(err)
	}
	return mapCacheError(s.cache.Invalidate(ctx, actorID, friendID))
}

func (s *Service) UnblockFriend(ctx context.Context, actorID, pathUserID, friendID int64) error {
	if actorID != pathUserID {
		return appcommon.NewError(appcommon.ForbiddenError)
	}
	if err := s.store.SetFriendStatus(ctx, actorID, friendID, FriendBlocked, FriendNormal); err != nil {
		return mapSocialError(err)
	}
	return mapCacheError(s.cache.Invalidate(ctx, actorID, friendID))
}

func (s *Service) CreateGroup(ctx context.Context, actorID, legacyCreatorID int64, memberIDs []int64) (CreateGroupResult, error) {
	if legacyCreatorID != 0 && legacyCreatorID != actorID {
		return CreateGroupResult{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	sessionID := s.ids.NextID()
	name := "RelayIM 群聊"
	if err := s.store.CreateGroup(ctx, sessionID, actorID, memberIDs, name); err != nil {
		return CreateGroupResult{}, mapSocialError(err)
	}
	count := len(uniquePositive(append(memberIDs, actorID)))
	return CreateGroupResult{SessionID: strconv.FormatInt(sessionID, 10), SessionName: name, SessionType: SessionGroup, CreatorID: strconv.FormatInt(actorID, 10), MembersCount: count}, nil
}

func (s *Service) InviteGroup(ctx context.Context, actorID, legacyInviterID, sessionID int64, inviteeIDs []int64) ([]int64, []int64, error) {
	if legacyInviterID != 0 && legacyInviterID != actorID {
		return nil, nil, appcommon.NewError(appcommon.ForbiddenError)
	}
	success, failed, err := s.store.InviteMembers(ctx, sessionID, actorID, inviteeIDs)
	if err != nil {
		return nil, nil, mapSocialError(err)
	}
	return success, failed, nil
}

func (s *Service) KickGroup(ctx context.Context, actorID, legacyOperatorID, sessionID int64, memberIDs []int64) ([]int64, error) {
	if legacyOperatorID != 0 && legacyOperatorID != actorID {
		return nil, appcommon.NewError(appcommon.ForbiddenError)
	}
	items, err := s.store.KickMembers(ctx, sessionID, actorID, memberIDs)
	if err != nil {
		return nil, mapSocialError(err)
	}
	return items, nil
}

func (s *Service) ExitGroup(ctx context.Context, actorID, legacyUserID, sessionID int64) error {
	if legacyUserID != 0 && legacyUserID != actorID {
		return appcommon.NewError(appcommon.ForbiddenError)
	}
	return mapSocialError(s.store.ExitGroup(ctx, sessionID, actorID))
}

func (s *Service) GroupMembers(ctx context.Context, actorID, sessionID int64, pageNum, pageSize int) (Page[GroupMemberDTO], error) {
	offset, limit, err := pageBounds(pageNum, pageSize)
	if err != nil {
		return Page[GroupMemberDTO]{}, err
	}
	rows, err := s.store.ListGroupMembers(ctx, actorID, sessionID, offset, limit+1)
	if err != nil {
		return Page[GroupMemberDTO]{}, mapSocialError(err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]GroupMemberDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, GroupMemberDTO{UserID: strconv.FormatInt(row.UserID, 10), Nickname: row.Nickname, Avatar: row.Avatar.String, Role: int32(row.Role)})
	}
	return Page[GroupMemberDTO]{Items: items, PageNum: pageNum, PageSize: pageSize, HasMore: hasMore}, nil
}

func (s *Service) UserGroups(ctx context.Context, actorID, pathUserID int64, pageNum, pageSize int) (Page[GroupDTO], error) {
	if actorID != pathUserID {
		return Page[GroupDTO]{}, appcommon.NewError(appcommon.ForbiddenError)
	}
	offset, limit, err := pageBounds(pageNum, pageSize)
	if err != nil {
		return Page[GroupDTO]{}, err
	}
	rows, err := s.store.ListUserGroups(ctx, actorID, offset, limit+1)
	if err != nil {
		return Page[GroupDTO]{}, appcommon.WrapError(appcommon.SystemError, err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]GroupDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, GroupDTO{SessionID: strconv.FormatInt(row.SessionID, 10), Name: row.Name, Avatar: row.Avatar, Role: int32(row.Role), MemberCount: row.MemberCount})
	}
	return Page[GroupDTO]{Items: items, PageNum: pageNum, PageSize: pageSize, HasMore: hasMore}, nil
}

func (s *Service) GroupMemberCount(ctx context.Context, actorID, sessionID int64) (int64, error) {
	count, err := s.store.CountGroupMembers(ctx, actorID, sessionID)
	if err != nil {
		return 0, mapSocialError(err)
	}
	return count, nil
}

func (s *Service) GetGroupMemberIDs(ctx context.Context, sessionID int64) ([]int64, error) {
	if sessionID <= 0 {
		return nil, ErrInvalidSocialInput
	}
	return s.store.FindMemberIDs(ctx, sessionID)
}

func (s *Service) GetUserInfo(ctx context.Context, userID int64) (Profile, error) {
	return s.store.FindProfile(ctx, userID)
}

func (s *Service) BatchGetUserInfos(ctx context.Context, userIDs []int64) ([]Profile, error) {
	if len(userIDs) > 500 {
		return nil, ErrInvalidSocialInput
	}
	return s.store.FindProfiles(ctx, userIDs)
}

func (s *Service) GetUserSessionRole(ctx context.Context, userID, sessionID int64) (int64, error) {
	return s.store.FindRole(ctx, userID, sessionID)
}

func (s *Service) ValidateSingleMessage(ctx context.Context, senderID, receiverID, sessionID int64) (bool, string, int32, error) {
	profiles, err := s.store.FindProfiles(ctx, []int64{senderID, receiverID})
	if err != nil {
		return false, "", 0, err
	}
	state := make(map[int64]int64, len(profiles))
	for _, profile := range profiles {
		state[profile.UserID] = profile.State
	}
	if value, ok := state[senderID]; !ok || value != 0 {
		return false, "SENDER_DISABLED", 91006, nil
	}
	if value, ok := state[receiverID]; !ok || value != 0 {
		return false, "RECEIVER_DISABLED", 91007, nil
	}
	sessionOK, err := s.store.SingleSessionExists(ctx, senderID, receiverID, sessionID)
	if err != nil {
		return false, "", 0, err
	}
	if !sessionOK {
		return false, "INVALID_SESSION", 91008, nil
	}
	senderStatus, err := s.cachedFriendStatus(ctx, senderID, receiverID)
	if errors.Is(err, ErrSocialNotFound) {
		return false, "NOT_FRIEND", 91002, nil
	}
	if err != nil {
		return false, "", 0, err
	}
	receiverStatus, err := s.cachedFriendStatus(ctx, receiverID, senderID)
	if errors.Is(err, ErrSocialNotFound) {
		return false, "NOT_FRIEND", 91002, nil
	}
	if err != nil {
		return false, "", 0, err
	}
	if senderStatus == FriendDeleted {
		return false, "FRIEND_DELETED", 91004, nil
	}
	if senderStatus != FriendNormal {
		return false, "NOT_FRIEND", 91002, nil
	}
	if receiverStatus == FriendBlocked {
		return false, "BLOCKED_BY_RECEIVER", 91003, nil
	}
	if receiverStatus != FriendNormal {
		return false, "NOT_FRIEND", 91002, nil
	}
	return true, "", 0, nil
}

func (s *Service) cachedFriendStatus(ctx context.Context, userID, friendID int64) (int64, error) {
	status, found, err := s.cache.Get(ctx, userID, friendID)
	if err != nil {
		return 0, err
	}
	if found {
		return status, nil
	}
	status, err = s.store.FriendStatus(ctx, userID, friendID)
	if err != nil {
		return 0, err
	}
	if err = s.cache.Set(ctx, userID, friendID, status, friendStatusCacheTTL); err != nil {
		return 0, err
	}
	return status, nil
}

func (s *Service) ValidateGroupMessage(ctx context.Context, senderID, sessionID int64) (bool, string, int32, error) {
	err := s.store.ValidateGroupMembership(ctx, senderID, sessionID)
	if errors.Is(err, ErrSocialForbidden) {
		return false, "NOT_GROUP_MEMBER", 91005, nil
	}
	if err != nil {
		return false, "", 0, err
	}
	return true, "", 0, nil
}

func friendDTO(view FriendView) FriendDTO {
	return FriendDTO{UserID: strconv.FormatInt(view.UserID, 10), Nickname: view.Nickname, Avatar: view.Avatar.String, Email: view.Email.String, Phone: view.Phone.String, Signature: view.Description.String, Gender: int32(view.Gender), SessionID: positiveString(view.SessionID), Status: int32(view.Status)}
}

func positiveString(value int64) string {
	if value <= 0 {
		return ""
	}
	return strconv.FormatInt(value, 10)
}

func pageBounds(pageNum, pageSize int) (int, int, error) {
	if pageNum < 1 || pageSize < 1 || pageSize > 100 {
		return 0, 0, appcommon.NewError(appcommon.InvalidParameter)
	}
	return (pageNum - 1) * pageSize, pageSize, nil
}

func mapCacheError(err error) error {
	if err == nil {
		return nil
	}
	return appcommon.WrapError(appcommon.DependencyError, err)
}

func mapSocialError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalidSocialInput):
		return appcommon.NewError(appcommon.InvalidParameter)
	case errors.Is(err, ErrSocialNotFound):
		return appcommon.NewError(appcommon.NotFoundError)
	case errors.Is(err, ErrSocialConflict):
		return appcommon.NewError(appcommon.ConflictError)
	case errors.Is(err, ErrSocialForbidden):
		return appcommon.NewError(appcommon.ForbiddenError)
	default:
		return appcommon.WrapError(appcommon.SystemError, err)
	}
}
