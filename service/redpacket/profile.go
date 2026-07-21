package redpacket

import (
	"context"
	"errors"

	"github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"
)

type RPCProfileSource struct{ client pb.UserRpcClient }

func NewRPCProfileSource(client pb.UserRpcClient) (*RPCProfileSource, error) {
	if client == nil {
		return nil, errors.New("red packet profile RPC is required")
	}
	return &RPCProfileSource{client: client}, nil
}
func (s *RPCProfileSource) Batch(ctx context.Context, ids []int64) (map[int64]Profile, error) {
	response, err := s.client.BatchGetUserInfos(ctx, &pb.BatchGetUserInfosReq{UserIds: ids})
	if err != nil {
		return nil, err
	}
	result := make(map[int64]Profile, len(response.Users))
	for _, user := range response.Users {
		result[user.UserId] = Profile{UserID: user.UserId, Nickname: user.Nickname, Avatar: user.Avatar}
	}
	return result, nil
}
