// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package group

import (
	"net/http"

	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/logic/group"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/svc"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func KickGroupMembersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.KickGroupMembersRequest
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := group.NewKickGroupMembersLogic(r.Context(), svcCtx)
		resp, err := l.KickGroupMembers(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
