// Package tools 定义 Orca 的工具体系抽象。
//
// 本包只描述工具的执行契约，不包含任何具体工具或注册表实现：
// Tool 是一个可被模型调用的能力，Definition 描述提供给模型的声明，
// Execute 负责执行调用并返回结果；Call / Result 描述调用与结果，
// Registry 描述工具集合的注册与调度，Error 是工具错误的统一抽象。
//
// 具体工具（本地函数、前端工具、MCP 工具等）由其他包实现 Tool。
package tools

import (
	"context"
	"encoding/json"

	"github.com/xiws/orca/internal/llm"
)

// Tool 是可由模型调用的单个工具。
// 实现负责声明工具的元信息，并执行模型发起的调用。
type Tool interface {
	// Definition 返回提供给模型的工具声明（名称、描述、参数 JSON Schema）。
	Definition() llm.Tool
	// Execute 执行一次工具调用。call.Arguments 应匹配 Definition.Parameters。
	// 返回的 Result 是将回传给模型的结果；模型可据此调整的失败
	// （例如参数不合法、目标不存在）通过 Result.IsError 表达。
	// 返回非 nil error 表示调用本身无法完成，由调用方统一处理。
	Execute(ctx context.Context, call Call) (Result, error)
}

// Call 是一次工具调用。
type Call struct {
	// ID 是调用的唯一标识，通常来自 llm.ToolCall.ID，可为空。
	ID string
	// Name 是工具名。
	Name string
	// Arguments 是工具参数的 JSON 对象。
	Arguments json.RawMessage
}

// Result 是一次工具调用的结果。
type Result struct {
	// Content 是回传给模型的文本结果。
	Content string
	// Data 是可选的结构化结果，供展示或后续处理使用。
	Data any
	// IsError 表示工具执行失败，Content 描述失败原因，结果仍会回传给模型。
	IsError bool
}
