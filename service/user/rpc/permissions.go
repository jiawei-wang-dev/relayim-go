package rpc

import "github.com/jiawei-wang-dev/relayim-go/service/user/rpc/pb"

// AllowServiceRPC is deny-by-default, including newly added methods.
// All deployed services currently share one internal key; this is an internal
// trust boundary, not isolation from another compromised key-holding service.
func AllowServiceRPC(service, method string) bool {
	switch service {
	case "realtime":
		return method == pb.UserRpc_ValidateSingleMessage_FullMethodName || method == pb.UserRpc_ValidateGroupMessage_FullMethodName || method == pb.UserRpc_ReserveMessageIdentity_FullMethodName || method == pb.UserRpc_GetUserInfo_FullMethodName || method == pb.UserRpc_GetUserSessionRole_FullMethodName
	case "message-worker":
		return method == pb.UserRpc_GetGroupMemberIds_FullMethodName
	case "redpacket":
		return method == pb.UserRpc_BatchGetUserInfos_FullMethodName
	default:
		return false
	}
}
