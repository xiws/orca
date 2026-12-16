// Package llm 定义 Orca 与大模型交互的抽象。
//
// 本包只描述交互契约，不包含任何具体 Provider 协议或网络实现：
// Client 是一次模型调用的入口，Request / Message / Tool 描述输入，
// Response / Stream 描述输出。具体协议实现（如 OpenAI completions、
// Anthropic messages）由其他包实现 Client 与 Stream。
package llm

import (
	"context"
	"encoding/json"
)

// Role 是消息的角色。
type Role string

const (
	// RoleSystem 是系统指令消息。
	RoleSystem Role = "system"
	// RoleUser 是用户消息。
	RoleUser Role = "user"
	// RoleAssistant 是模型生成的回复消息。
	RoleAssistant Role = "assistant"
	// RoleTool 是工具执行结果消息。
	RoleTool Role = "tool"
)

// Message 是对话中的一条消息。
type Message struct {
	// Role 是消息角色。
	Role Role
	// Content 是消息的文本内容。
	Content string
	// Reasoning 是模型的思考内容，仅 assistant 消息可能非空。
	Reasoning string
	// ToolCalls 是 assistant 请求的工具调用。
	ToolCalls []ToolCall
	// ToolCallID 是 RoleTool 消息对应的 ToolCall.ID。
	ToolCallID string
	// Name 是工具名或参与者名，可为空。
	Name string
}

// ToolCall 是模型发起的一次工具调用。
type ToolCall struct {
	// ID 是调用的唯一标识，用于把工具结果关联回调用。
	ID string
	// Name 是工具名。
	Name string
	// Arguments 是工具参数的 JSON 对象。
	Arguments json.RawMessage
}

// Tool 是提供给模型调用的工具声明。
type Tool struct {
	// Name 是工具名。
	Name string
	// Description 告诉模型这个工具的用途。
	Description string
	// Parameters 是工具参数的 JSON Schema。
	Parameters json.RawMessage
}

// ToolChoiceMode 指定模型应如何使用工具。
type ToolChoiceMode string

const (
	// ToolChoiceAuto 由模型自行决定是否调用工具。
	ToolChoiceAuto ToolChoiceMode = "auto"
	// ToolChoiceNone 禁止模型调用工具。
	ToolChoiceNone ToolChoiceMode = "none"
	// ToolChoiceRequired 要求模型必须调用至少一个工具。
	ToolChoiceRequired ToolChoiceMode = "required"
	// ToolChoiceTool 要求模型调用 Name 指定的工具。
	ToolChoiceTool ToolChoiceMode = "tool"
)

// ToolChoice 控制模型对工具的选择。
// 零值表示不做额外约束，由具体实现使用默认行为。
type ToolChoice struct {
	Mode ToolChoiceMode
	// Name 仅在 Mode 为 ToolChoiceTool 时有效。
	Name string
}

// Request 是一次对话请求。
type Request struct {
	// Messages 是按时间顺序排列的对话消息。
	Messages []Message
	// Tools 是本次请求可用的工具，为空表示不提供工具。
	Tools []Tool
	// ToolChoice 控制工具选择，零值表示使用默认行为。
	ToolChoice ToolChoice
	// Temperature 覆盖模型默认温度，nil 表示使用默认值。
	Temperature *float64
	// MaxTokens 是本次回复允许的最大输出 token 数，0 表示使用默认值。
	MaxTokens int
	// Stop 是使模型停止生成的序列。
	Stop []string
}

// FinishReason 是模型结束生成的原因。
type FinishReason string

const (
	// FinishReasonStop 表示模型自然结束生成。
	FinishReasonStop FinishReason = "stop"
	// FinishReasonLength 表示达到最大输出 token 数。
	FinishReasonLength FinishReason = "length"
	// FinishReasonToolCalls 表示模型发起工具调用而结束。
	FinishReasonToolCalls FinishReason = "tool_calls"
	// FinishReasonContentFilter 表示输出被内容策略拦截。
	FinishReasonContentFilter FinishReason = "content_filter"
)

// Usage 是一次调用的 token 用量。
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// Response 是一次对话请求的完整结果。
type Response struct {
	// Message 是模型生成的 assistant 消息，包含文本、思考与工具调用。
	Message Message
	// FinishReason 是模型结束生成的原因。
	FinishReason FinishReason
	// Usage 是本次调用的 token 用量。
	Usage Usage
}

// Client 是与单个模型交互的抽象入口。
// 一个 Client 对应配置中选定的一个模型，调用方通过它发送对话请求。
type Client interface {
	// Model 返回该客户端绑定的模型 ID。
	Model() string
	// Chat 发送请求并等待模型返回完整响应。
	Chat(ctx context.Context, req Request) (Response, error)
	// Stream 发送请求并返回增量事件流。
	// 调用方使用完毕后必须调用 Stream.Close 释放资源。
	Stream(ctx context.Context, req Request) (Stream, error)
}
