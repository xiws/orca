// Package openai 实现 openai-completions 类型的模型客户端。
//
// 它把 llm 包的抽象映射到 OpenAI Chat Completions 协议（/chat/completions），
// 支持非流式 Chat 与基于 SSE 的增量 Stream，可对接 OpenAI 及兼容该协议的服务
// （例如 Ollama、DeepSeek、DashScope compatible-mode 等）。
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/settings/provider"
)

// APIType 是本实现处理的 Provider API 类型。
const APIType = "openai-completions"

// maxErrorBodyBytes 限制读取错误响应体的长度。
const maxErrorBodyBytes = 64 << 10

// Config 是创建 Client 所需的配置。
type Config struct {
	// Provider 是 Provider ID，用于错误信息。
	Provider string
	// Model 是请求使用的模型 ID。
	Model string
	// BaseURL 是接口根地址，例如 https://api.example.com/v1。
	BaseURL string
	// APIKey 是接口密钥，为空时不发送 Authorization 头。
	APIKey string
	// Timeout 是请求超时时间，0 表示不设置额外超时（由 ctx 控制）。
	// 指定 HTTPClient 时忽略该字段。
	Timeout time.Duration
	// HTTPClient 是可选的 HTTP 客户端，未指定时按 Timeout 创建。
	HTTPClient *http.Client
}

// Client 实现 llm.Client，对应 openai-completions 协议下的单个模型。
type Client struct {
	provider   string
	model      string
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// 编译期断言 Client 实现了 llm.Client。
var _ llm.Client = (*Client)(nil)

// New 按 Config 创建 Client。
func New(cfg Config) (*Client, error) {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, fmt.Errorf("openai: empty model")
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		return nil, fmt.Errorf("openai: empty base url")
	}
	if cfg.Timeout < 0 {
		return nil, fmt.Errorf("openai: negative timeout %s", cfg.Timeout)
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.Timeout}
	}
	return &Client{
		provider:   cfg.Provider,
		model:      model,
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     cfg.APIKey,
		httpClient: httpClient,
	}, nil
}

// NewFromModelInfo 从 Provider 设置中的模型视图创建 Client。
func NewFromModelInfo(info provider.ModelInfo) (*Client, error) {
	if info.Provider == nil {
		return nil, fmt.Errorf("openai: nil provider in model info")
	}
	p := info.Provider
	if api := p.API(); api != "" && api != APIType {
		return nil, fmt.Errorf("openai: provider %q has api %q, want %q", p.ID(), api, APIType)
	}
	var timeout time.Duration
	if ms := p.TimeoutMs(); ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	return New(Config{
		Provider: p.ID(),
		Model:    info.Model.ID,
		BaseURL:  p.BaseURL(),
		APIKey:   p.ResolveAPIKey(),
		Timeout:  timeout,
	})
}

// Model 返回该客户端绑定的模型 ID。
func (c *Client) Model() string {
	return c.model
}

// Chat 发送非流式请求并等待完整响应。
func (c *Client) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	payload, err := c.encodeRequest(req, false)
	if err != nil {
		return llm.Response{}, c.wrap("build request", err)
	}
	httpReq, err := c.newHTTPRequest(ctx, payload, false)
	if err != nil {
		return llm.Response{}, c.wrap("build request", err)
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return llm.Response{}, c.wrap("request failed", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return llm.Response{}, c.wrap("read response", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return llm.Response{}, c.httpError(resp.StatusCode, body)
	}

	var out chatResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return llm.Response{}, c.wrap("decode response", err)
	}
	if msg, code, ok := apiErrorFrom(out.Error); ok {
		return llm.Response{}, c.apiError(0, code, msg)
	}
	if len(out.Choices) == 0 {
		return llm.Response{}, c.apiError(0, "", "response has no choices")
	}

	choice := out.Choices[0]
	message := llm.Message{
		Role:      llm.RoleAssistant,
		Content:   string(choice.Message.Content),
		Reasoning: reasoningText(choice.Message.ReasoningContent, choice.Message.Reasoning),
	}
	for _, tc := range choice.Message.ToolCalls {
		message.ToolCalls = append(message.ToolCalls, llm.ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: argumentsRaw(tc.Function.Arguments),
		})
	}

	var usage llm.Usage
	if out.Usage != nil {
		usage = out.Usage.toUsage()
	}
	return llm.Response{
		Message:      message,
		FinishReason: mapFinishReason(choice.FinishReason),
		Usage:        usage,
	}, nil
}

// Stream 发送流式请求并返回增量事件流。
func (c *Client) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	payload, err := c.encodeRequest(req, true)
	if err != nil {
		return nil, c.wrap("build request", err)
	}
	httpReq, err := c.newHTTPRequest(ctx, payload, true)
	if err != nil {
		return nil, c.wrap("build request", err)
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, c.wrap("request failed", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return nil, c.httpError(resp.StatusCode, body)
	}
	return newStream(c, resp.Body), nil
}

func (c *Client) endpoint() string {
	const suffix = "/chat/completions"
	if strings.HasSuffix(c.baseURL, suffix) {
		return c.baseURL
	}
	return c.baseURL + suffix
}

func (c *Client) encodeRequest(req llm.Request, stream bool) ([]byte, error) {
	body, err := buildRequest(req, c.model, stream)
	if err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

func (c *Client) newHTTPRequest(ctx context.Context, payload []byte, stream bool) (*http.Request, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	return httpReq, nil
}

func (c *Client) wrap(message string, err error) *llm.Error {
	return &llm.Error{
		Provider: c.provider,
		Model:    c.model,
		Message:  message,
		Err:      err,
	}
}

func (c *Client) apiError(status int, code, message string) *llm.Error {
	return &llm.Error{
		Provider:   c.provider,
		Model:      c.model,
		StatusCode: status,
		Code:       code,
		Message:    message,
	}
}

func (c *Client) httpError(status int, body []byte) *llm.Error {
	msg, code := parseAPIError(body)
	if msg == "" {
		msg = http.StatusText(status)
	}
	return c.apiError(status, code, msg)
}

// buildRequest 把 llm.Request 转换为 chat/completions 请求体。
func buildRequest(req llm.Request, model string, stream bool) (*chatRequest, error) {
	out := &chatRequest{
		Model:       model,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stop:        append([]string(nil), req.Stop...),
		Stream:      stream,
	}
	if stream {
		out.StreamOptions = &streamOptions{IncludeUsage: true}
	}

	out.Messages = make([]requestMessage, 0, len(req.Messages))
	for i, m := range req.Messages {
		rm := requestMessage{
			Role:    string(m.Role),
			Content: m.Content,
			Name:    m.Name,
		}
		switch m.Role {
		case llm.RoleSystem, llm.RoleUser:
		case llm.RoleAssistant:
			rm.ReasoningContent = m.Reasoning
			for j, tc := range m.ToolCalls {
				if tc.ID == "" {
					return nil, fmt.Errorf("message %d tool call %d: empty id", i, j)
				}
				if tc.Name == "" {
					return nil, fmt.Errorf("message %d tool call %d: empty name", i, j)
				}
				args := "{}"
				if trimmed := bytes.TrimSpace(tc.Arguments); len(trimmed) > 0 {
					args = string(trimmed)
				}
				rm.ToolCalls = append(rm.ToolCalls, requestToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: requestFunctionCall{
						Name:      tc.Name,
						Arguments: args,
					},
				})
			}
		case llm.RoleTool:
			if m.ToolCallID == "" {
				return nil, fmt.Errorf("message %d: tool message missing tool call id", i)
			}
			rm.ToolCallID = m.ToolCallID
		default:
			return nil, fmt.Errorf("message %d: unsupported role %q", i, m.Role)
		}
		out.Messages = append(out.Messages, rm)
	}

	for i, t := range req.Tools {
		if t.Name == "" {
			return nil, fmt.Errorf("tool %d: empty name", i)
		}
		params := t.Parameters
		if len(bytes.TrimSpace(params)) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out.Tools = append(out.Tools, requestTool{
			Type: "function",
			Function: requestToolFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			},
		})
	}

	switch req.ToolChoice.Mode {
	case "":
		// 零值表示使用默认行为，不发送 tool_choice。
	case llm.ToolChoiceAuto, llm.ToolChoiceNone, llm.ToolChoiceRequired:
		out.ToolChoice = string(req.ToolChoice.Mode)
	case llm.ToolChoiceTool:
		if req.ToolChoice.Name == "" {
			return nil, errors.New("tool choice mode is tool but name is empty")
		}
		out.ToolChoice = toolChoiceFunction{
			Type:     "function",
			Function: toolChoiceName{Name: req.ToolChoice.Name},
		}
	default:
		return nil, fmt.Errorf("unsupported tool choice mode %q", req.ToolChoice.Mode)
	}
	return out, nil
}

func reasoningText(primary, fallback contentText) string {
	if primary != "" {
		return string(primary)
	}
	return string(fallback)
}

// argumentsRaw 把函数参数字符串转换为 JSON 原始字节，空值规范化为 {}。
func argumentsRaw(args string) json.RawMessage {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return json.RawMessage("{}")
	}
	return json.RawMessage(trimmed)
}

func mapFinishReason(reason string) llm.FinishReason {
	switch reason {
	case "":
		return ""
	case "stop":
		return llm.FinishReasonStop
	case "length":
		return llm.FinishReasonLength
	case "tool_calls", "function_call":
		return llm.FinishReasonToolCalls
	case "content_filter":
		return llm.FinishReasonContentFilter
	default:
		return llm.FinishReason(reason)
	}
}
