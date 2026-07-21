// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package redpacket

import (
	"net/http"

	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/logic/redpacket"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/svc"
	"github.com/jiawei-wang-dev/relayim-go/service/contract/httpgen/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func GetRedPacketDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.RedPacketDetailRequest
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		l := redpacket.NewGetRedPacketDetailLogic(r.Context(), svcCtx)
		resp, err := l.GetRedPacketDetail(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
