package common

type Response[T any] struct {
	Code    int    `json:"code"`
	Data    T      `json:"data"`
	Message string `json:"message"`
}

func Success[T any](data T) Response[T] {
	return Response[T]{Code: OK.Code, Data: data, Message: OK.Message}
}

func Failure(err error) Response[any] {
	code := CodeOf(err)
	return Response[any]{Code: code.Code, Data: nil, Message: code.Message}
}
