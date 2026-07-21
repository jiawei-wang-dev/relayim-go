// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package notification

import (
	"net/http"

	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/logic/notification"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/svc"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func MarkAsReadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.MarkAsReadReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := notification.NewMarkAsReadLogic(r.Context(), svcCtx)
		resp, err := l.MarkAsRead(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
