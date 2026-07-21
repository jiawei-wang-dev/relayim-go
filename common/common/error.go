package common

import (
	"errors"
	"fmt"
)

type ErrorCode struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var (
	OK                = ErrorCode{Code: 0, Message: "ok"}
	ParamsError       = ErrorCode{Code: 40000, Message: "请求参数错误"}
	NotLoginError     = ErrorCode{Code: 40100, Message: "未登录"}
	NoAuthError       = ErrorCode{Code: 40101, Message: "无权限"}
	ForbiddenError    = ErrorCode{Code: 40300, Message: "禁止访问"}
	NotFoundError     = ErrorCode{Code: 40400, Message: "请求数据不存在"}
	SystemError       = ErrorCode{Code: 50000, Message: "系统内部异常"}
	OperationError    = ErrorCode{Code: 50001, Message: "操作失败"}
	InvalidConfig     = ErrorCode{Code: 50002, Message: "配置无效"}
	DependencyError   = ErrorCode{Code: 50003, Message: "依赖服务不可用"}
	InvalidParameter  = ErrorCode{Code: 50004, Message: "参数校验失败"}
	InvalidCredential = ErrorCode{Code: 40102, Message: "账号或凭据无效"}
	InvalidToken      = ErrorCode{Code: 40103, Message: "令牌无效或已过期"}
	ConflictError     = ErrorCode{Code: 40900, Message: "资源冲突"}
	RateLimitError    = ErrorCode{Code: 42900, Message: "请求过于频繁"}
)

type BusinessError struct {
	code    ErrorCode
	message string
	cause   error
}

func NewError(code ErrorCode) error {
	return &BusinessError{code: code, message: code.Message}
}

func NewErrorWithMessage(code ErrorCode, message string) error {
	if message == "" {
		message = code.Message
	}
	return &BusinessError{code: code, message: message}
}

func WrapError(code ErrorCode, cause error) error {
	if cause == nil {
		return NewError(code)
	}
	return &BusinessError{code: code, message: code.Message, cause: cause}
}

func (e *BusinessError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return e.message
}

func (e *BusinessError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func (e *BusinessError) ErrorCode() ErrorCode {
	if e == nil {
		return SystemError
	}
	return ErrorCode{Code: e.code.Code, Message: e.message}
}

func CodeOf(err error) ErrorCode {
	if err == nil {
		return OK
	}
	var businessErr *BusinessError
	if errors.As(err, &businessErr) {
		return businessErr.ErrorCode()
	}
	return SystemError
}

func IsCode(err error, code ErrorCode) bool {
	return CodeOf(err).Code == code.Code
}

func FormatCause(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%T", err)
}
