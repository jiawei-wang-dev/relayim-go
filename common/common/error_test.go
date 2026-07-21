package common_test

import (
	"errors"
	"testing"

	"github.com/jiawei-wang-dev/relayim-go/common/common"
	"github.com/jiawei-wang-dev/relayim-go/tests/testutil"
)

func TestBusinessErrorPreservesCodeAndCause(t *testing.T) {
	cause := errors.New("database unavailable")
	err := common.WrapError(common.DependencyError, cause)

	testutil.Equal(t, common.DependencyError, common.CodeOf(err))
	if !errors.Is(err, cause) {
		t.Fatal("wrapped cause is not discoverable")
	}
}

func TestUnknownErrorMapsToSystemError(t *testing.T) {
	response := common.Failure(errors.New("internal detail"))
	testutil.Equal(t, common.SystemError.Code, response.Code)
	testutil.Equal(t, common.SystemError.Message, response.Message)
}

func TestSuccessResponse(t *testing.T) {
	response := common.Success("relayim")
	testutil.Equal(t, common.OK.Code, response.Code)
	testutil.Equal(t, "relayim", response.Data)
}
