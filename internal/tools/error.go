package tools

import "strings"

// Error 是工具调用错误的统一抽象。
// 具体实现应把工具注册、查找与执行错误映射为该类型，便于上层统一处理。
type Error struct {
	// Tool 是出错工具的名称，可为空。
	Tool string
	// CallID 是出错调用的标识，可为空。
	CallID string
	// Code 是错误码，例如 "not_found"、"invalid_arguments"、"execution"，可为空。
	Code string
	// Message 是错误描述。
	Message string
	// Err 是底层错误，可为空。
	Err error
}

func (e *Error) Error() string {
	parts := make([]string, 0, 6)
	if e.Tool != "" {
		parts = append(parts, e.Tool)
	}
	if e.CallID != "" {
		parts = append(parts, e.CallID)
	}
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	msg := strings.Join(parts, " ")
	if e.Message != "" {
		if msg != "" {
			msg += ": "
		}
		msg += e.Message
	}
	if e.Err != nil {
		if msg != "" {
			msg += ": "
		}
		msg += e.Err.Error()
	}
	if msg == "" {
		return "tools: unknown error"
	}
	return "tools: " + msg
}

// Unwrap 返回底层错误。
func (e *Error) Unwrap() error {
	return e.Err
}
