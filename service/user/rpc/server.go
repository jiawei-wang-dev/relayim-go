package rpc

import (
	"context"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/relayim-go/common/auth"
	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/common/event"
	relaymetrics "github.com/jiawei-wang-dev/relayim-go/common/metrics"
	"github.com/jiawei-wang-dev/relayim-go/service/message"
	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedUserRpcServer
	social     *social.Service
	identities MessageIdentityReservation
}

type MessageIdentityReservation struct {
	Store   *message.SQLMessageStore
	Signer  *auth.IdentitySigner
	Metrics *relaymetrics.Metrics
}

func NewServer(socialService *social.Service, identities ...MessageIdentityReservation) (*Server, error) {
	if socialService == nil {
		return nil, errors.New("user RPC social service is required")
	}
	s := &Server{social: socialService}
	if len(identities) > 0 {
		s.identities = identities[0]
	}
	return s, nil
}

func (s *Server) ReserveMessageIdentity(ctx context.Context, request *pb.ReserveMessageIdentityReq) (*pb.ReserveMessageIdentityResp, error) {
	started := time.Now()
	success := false
	defer func() {
		if s.identities.Metrics != nil {
			s.identities.Metrics.ObserveIdentityReservation(success, time.Since(started))
		}
	}()
	if request == nil || len(request.ProposedEvent) > 512<<10 {
		return nil, status.Error(codes.InvalidArgument, "invalid canonical proposal")
	}
	if s.identities.Store == nil || s.identities.Signer == nil {
		return nil, status.Error(codes.Unavailable, "message identity store unavailable")
	}
	identity, err := s.identities.Signer.VerifyRPC(ctx, pb.UserRpc_ReserveMessageIdentity_FullMethodName, request.ProposedEvent)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid service identity")
	}
	proposed, err := event.DecodeMessage(request.ProposedEvent)
	if err != nil || proposed.Payload.ClientMessageID == "" {
		return nil, status.Error(codes.InvalidArgument, "invalid canonical proposal")
	}
	if proposed.Payload.SenderID != identity.UserID {
		return nil, status.Error(codes.PermissionDenied, "sender identity mismatch")
	}
	canonical, stored, err := s.identities.Store.ReserveIdentity(ctx, proposed, request.ProposedEvent)
	if errors.Is(err, chatmsg.ErrInvalid) {
		return nil, status.Error(codes.InvalidArgument, "invalid message details")
	}
	if errors.Is(err, message.ErrInvalidReplyTarget) {
		return nil, status.Error(codes.FailedPrecondition, "invalid reply target")
	}
	if errors.Is(err, message.ErrMessageIdentityConflict) {
		return nil, status.Error(codes.AlreadyExists, "message identity conflicts")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "message identity store unavailable")
	}
	success = true
	return &pb.ReserveMessageIdentityResp{CanonicalEvent: canonical, Stored: stored}, nil
}

func (s *Server) GetGroupMemberIds(ctx context.Context, request *pb.SessionIdReq) (*pb.GroupMemberIdsResp, error) {
	if request == nil || request.SessionId <= 0 {
		return nil, status.Error(codes.InvalidArgument, "session_id must be positive")
	}
	ids, err := s.social.GetGroupMemberIDs(ctx, request.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.GroupMemberIdsResp{UserIds: ids}, nil
}

func (s *Server) GetUserInfo(ctx context.Context, request *pb.UserIdReq) (*pb.UserInfoResp, error) {
	if request == nil || request.UserId <= 0 {
		return nil, status.Error(codes.InvalidArgument, "user_id must be positive")
	}
	user, err := s.social.GetUserInfo(ctx, request.UserId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.UserInfoResp{UserId: user.UserID, Nickname: user.Nickname, Avatar: user.Avatar.String}, nil
}

func (s *Server) BatchGetUserInfos(ctx context.Context, request *pb.BatchGetUserInfosReq) (*pb.BatchGetUserInfosResp, error) {
	if request == nil || len(request.UserIds) > 500 {
		return nil, status.Error(codes.InvalidArgument, "user_ids must contain at most 500 values")
	}
	users, err := s.social.BatchGetUserInfos(ctx, request.UserIds)
	if err != nil {
		return nil, rpcError(err)
	}
	items := make([]*pb.BatchUserInfoItem, 0, len(users))
	for _, user := range users {
		items = append(items, &pb.BatchUserInfoItem{UserId: user.UserID, Nickname: user.Nickname, Avatar: user.Avatar.String})
	}
	return &pb.BatchGetUserInfosResp{Users: items}, nil
}

func (s *Server) GetUserSessionRole(ctx context.Context, request *pb.UserSessionRoleReq) (*pb.UserSessionRoleResp, error) {
	if request == nil || request.UserId <= 0 || request.SessionId <= 0 {
		return nil, status.Error(codes.InvalidArgument, "user_id and session_id must be positive")
	}
	role, err := s.social.GetUserSessionRole(ctx, request.UserId, request.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.UserSessionRoleResp{Role: int32(role)}, nil
}

func (s *Server) ValidateSingleMessage(ctx context.Context, request *pb.ValidateSingleMessageReq) (*pb.MessageValidateResp, error) {
	if request == nil || request.SenderId <= 0 || request.ReceiverId <= 0 || request.SessionId <= 0 || request.SenderId == request.ReceiverId {
		return nil, status.Error(codes.InvalidArgument, "single-message identifiers are invalid")
	}
	allowed, reason, code, err := s.social.ValidateSingleMessage(ctx, request.SenderId, request.ReceiverId, request.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.MessageValidateResp{Allowed: allowed, RejectReason: reason, ErrorCode: code}, nil
}

func (s *Server) ValidateGroupMessage(ctx context.Context, request *pb.ValidateGroupMessageReq) (*pb.MessageValidateResp, error) {
	if request == nil || request.SenderId <= 0 || request.SessionId <= 0 {
		return nil, status.Error(codes.InvalidArgument, "group-message identifiers are invalid")
	}
	allowed, reason, code, err := s.social.ValidateGroupMessage(ctx, request.SenderId, request.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.MessageValidateResp{Allowed: allowed, RejectReason: reason, ErrorCode: code}, nil
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, social.ErrInvalidSocialInput):
		return status.Error(codes.InvalidArgument, "invalid request")
	case errors.Is(err, social.ErrSocialNotFound):
		return status.Error(codes.NotFound, "resource not found")
	case errors.Is(err, social.ErrSocialForbidden):
		return status.Error(codes.PermissionDenied, "operation forbidden")
	default:
		return status.Error(codes.Internal, "user RPC dependency failed")
	}
}

var _ pb.UserRpcServer = (*Server)(nil)
