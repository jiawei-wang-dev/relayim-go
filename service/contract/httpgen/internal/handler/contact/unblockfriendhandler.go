// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package contact

import (
	"net/http"

	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/logic/contact"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/svc"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func UnblockFriendHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.UserIdAndReceiveuserIdReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := contact.NewUnblockFriendLogic(r.Context(), svcCtx)
		resp, err := l.UnblockFriend(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
