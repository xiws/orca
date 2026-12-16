package llm

import (
	"fmt"
	"strings"
)

// Error 是模型服务错误的统一抽象。
// 具体实现应把上游协议错误映射为该类型，便于上层统一处理。
type Error struct {
	// Provider 是出错的 Provider ID。
	Provider string
	// Model 是出错的模型 ID。
	Model string
	// StatusCode 是上游 HTTP 状态码，0 表示不适用。
	StatusCode int
	// Code 是上游错误码，可为空。
	Code string
	// Message 是错误描述。
	Message string
	// Err 是底层错误，可为空。
	Err error
}

func (e *Error) Error() string {
	parts := make([]string, 0, 6)
	if e.Provider != "" {
		parts = append(parts, e.Provider)
	}
	if e.Model != "" {
		parts = append(parts, e.Model)
	}
	if e.StatusCode != 0 {
		parts = append(parts, fmt.Sprintf("status %d", e.StatusCode))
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
		return "llm: unknown error"
	}
	return "llm: " + msg
}

// Unwrap 返回底层错误。
func (e *Error) Unwrap() error {
	return e.Err
}
