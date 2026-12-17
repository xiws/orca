package openai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xiws/orca/internal/llm"
)

// ---- 请求类型 ----

type chatRequest struct {
	Model         string           `json:"model"`
	Messages      []requestMessage `json:"messages"`
	Stream        bool             `json:"stream,omitempty"`
	StreamOptions *streamOptions   `json:"stream_options,omitempty"`
	Tools         []requestTool    `json:"tools,omitempty"`
	ToolChoice    any              `json:"tool_choice,omitempty"`
	Temperature   *float64         `json:"temperature,omitempty"`
	MaxTokens     int              `json:"max_tokens,omitempty"`
	Stop          []string         `json:"stop,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type requestMessage struct {
	Role             string            `json:"role"`
	Content          string            `json:"content"`
	ReasoningContent string            `json:"reasoning_content,omitempty"`
	ToolCalls        []requestToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string            `json:"tool_call_id,omitempty"`
	Name             string            `json:"name,omitempty"`
}

type requestToolCall struct {
	ID       string              `json:"id"`
	Type     string              `json:"type"`
	Function requestFunctionCall `json:"function"`
}

type requestFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type requestTool struct {
	Type     string              `json:"type"`
	Function requestToolFunction `json:"function"`
}

type requestToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type toolChoiceFunction struct {
	Type     string         `json:"type"`
	Function toolChoiceName `json:"function"`
}

type toolChoiceName struct {
	Name string `json:"name"`
}

// ---- 响应类型 ----

type chatResponse struct {
	Choices []responseChoice `json:"choices"`
	Usage   *responseUsage   `json:"usage"`
	Error   json.RawMessage  `json:"error"`
}

type responseChoice struct {
	Message      responseMessage `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type responseMessage struct {
	Role             string             `json:"role"`
	Content          contentText        `json:"content"`
	ReasoningContent contentText        `json:"reasoning_content"`
	Reasoning        contentText        `json:"reasoning"`
	ToolCalls        []responseToolCall `json:"tool_calls"`
}

type responseToolCall struct {
	ID       string               `json:"id"`
	Type     string               `json:"type"`
	Function responseFunctionCall `json:"function"`
}

type responseFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type responseUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (u *responseUsage) toUsage() llm.Usage {
	if u == nil {
		return llm.Usage{}
	}
	total := u.TotalTokens
	if total == 0 {
		total = u.PromptTokens + u.CompletionTokens
	}
	return llm.Usage{
		InputTokens:  u.PromptTokens,
		OutputTokens: u.CompletionTokens,
		TotalTokens:  total,
	}
}

// ---- 流式响应类型 ----

type streamChunk struct {
	Choices []streamChoice  `json:"choices"`
	Usage   *responseUsage  `json:"usage"`
	Error   json.RawMessage `json:"error"`
}

type streamChoice struct {
	Delta        streamDelta `json:"delta"`
	FinishReason *string     `json:"finish_reason"`
}

type streamDelta struct {
	Content          contentText      `json:"content"`
	ReasoningContent contentText      `json:"reasoning_content"`
	Reasoning        contentText      `json:"reasoning"`
	ToolCalls        []streamToolCall `json:"tool_calls"`
}

type streamToolCall struct {
	Index    int                    `json:"index"`
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Function streamToolCallFunction `json:"function"`
}

type streamToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ---- 错误类型 ----

type apiError struct {
	Message string    `json:"message"`
	Type    string    `json:"type"`
	Param   any       `json:"param"`
	Code    errorCode `json:"code"`
}

type errorCode string

func (c *errorCode) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*c = errorCode(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err == nil {
		*c = errorCode(n.String())
		return nil
	}
	*c = ""
	return nil
}

type errorEnvelope struct {
	Error json.RawMessage `json:"error"`
}

// parseAPIError 从 HTTP 错误响应体解析错误描述与错误码。
func parseAPIError(body []byte) (message, code string) {
	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err == nil && len(bytes.TrimSpace(env.Error)) > 0 {
		if msg, c, ok := apiErrorFrom(env.Error); ok {
			return msg, c
		}
	}
	var direct apiError
	if err := json.Unmarshal(body, &direct); err == nil {
		if msg, c, ok := normalizeAPIError(&direct); ok {
			return msg, c
		}
	}
	return strings.TrimSpace(string(body)), ""
}

// apiErrorFrom 尝试把 error 字段解析为错误对象或字符串。
func apiErrorFrom(raw json.RawMessage) (message, code string, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", "", false
	}
	var obj apiError
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if msg, c, ok := normalizeAPIError(&obj); ok {
			return msg, c, true
		}
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil && s != "" {
		return s, "", true
	}
	return "", "", false
}

func normalizeAPIError(e *apiError) (message, code string, ok bool) {
	msg := e.Message
	if msg == "" {
		msg = e.Type
	}
	code = string(e.Code)
	if code == "" {
		code = e.Type
	}
	if msg == "" && code == "" {
		return "", "", false
	}
	return msg, code, true
}

// contentText 兼容 content 为字符串、null 或文本片段数组的情况。
type contentText string

func (c *contentText) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*c = contentText(s)
		return nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(trimmed, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Text != "" {
				b.WriteString(p.Text)
			}
		}
		*c = contentText(b.String())
		return nil
	}
	return fmt.Errorf("openai: unsupported content value: %s", trimmed)
}
