package middleware

import (
	"encoding/json"
	"net/http"

	"github.com/jiawei-wang-dev/relayim-go/common/common"
)

type PanicReporter interface {
	ReportRecoveredPanic()
}

func RecoverBoundary(next http.Handler, reporter PanicReporter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() == nil {
				return
			}
			if reporter != nil {
				reporter.ReportRecoveredPanic()
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(common.Failure(common.NewError(common.SystemError)))
		}()
		next.ServeHTTP(w, r)
	})
}
