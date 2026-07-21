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

func ModifyFriendApplicationStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ModifyFriendApplicationStatusReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := contact.NewModifyFriendApplicationStatusLogic(r.Context(), svcCtx)
		err := l.ModifyFriendApplicationStatus(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.Ok(w)
		}
	}
}
