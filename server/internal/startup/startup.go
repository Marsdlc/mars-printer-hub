// Package startup 定义拒绝启动时给用户看的错误。
package startup

import "fmt"

// Error 说明为什么不能启动，以及用户该怎么处理。
type Error struct {
	Message string
	Action  string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s：%v", e.Message, e.Cause)
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// Fail 创建一个启动错误。cause 不能含密码等敏感内容。
func Fail(message, action string, cause error) error {
	return &Error{Message: message, Action: action, Cause: cause}
}
