package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/settings/provider"
)

func floatPtr(v float64) *float64 { return &v }

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{BaseURL: "http://x"}); err == nil {
		t.Error("expected error for empty model")
	}
	if _, err := New(Config{Model: "m"}); err == nil {
		t.Error("expected error for empty base url")
	}
	if _, err := New(Config{Model: "m", BaseURL: "http://x", Timeout: -time.Second}); err == nil {
		t.Error("expected error for negative timeout")
	}
	c, err := New(Config{Provider: "p", Model: "m", BaseURL: "http://x/v1/"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.Model() != "m" {
		t.Errorf("Model() = %q, want m", c.Model())
	}
	if got := c.endpoint(); got != "http://x/v1/chat/completions" {
		t.Errorf("endpoint() = %q", got)
	}
	c2, err := New(Config{Model: "m", BaseURL: "http://x/v1/chat/completions"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := c2.endpoint(); got != "http://x/v1/chat/completions" {
		t.Errorf("endpoint() with full path = %q", got)
	}
}

func TestChat(t *testing.T) {
	var gotPath, gotMethod, gotAuth, gotAccept string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
			"id": "chatcmpl-1",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": "hello",
					"reasoning_content": "think",
					"tool_calls": [{
						"id": "call_1",
						"type": "function",
						"function": {"name": "get_weather", "arguments": "{\"city\":\"Paris\"}"}
					}]
				},
				"finish_reason": "tool_calls"
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`)
	}))
	defer srv.Close()

	c, err := New(Config{
		Provider: "test-provider",
		Model:    "test-model",
		BaseURL:  srv.URL + "/v1",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	req := llm.Request{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "you are helpful"},
			{Role: llm.RoleUser, Content: "hi"},
			{
				Role:      llm.RoleAssistant,
				Content:   "calling",
				Reasoning: "need weather",
				ToolCalls: []llm.ToolCall{
					{ID: "call_0", Name: "get_weather", Arguments: json.RawMessage(`{"city":"Tokyo"}`)},
					{ID: "call_1", Name: "ping", Arguments: nil},
				},
			},
			{Role: llm.RoleTool, Content: "sunny", ToolCallID: "call_0", Name: "get_weather"},
		},
		Tools: []llm.Tool{{
			Name:        "get_weather",
			Description: "get weather",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`),
		}, {
			Name: "no_params",
		}},
		ToolChoice:  llm.ToolChoice{Mode: llm.ToolChoiceTool, Name: "get_weather"},
		Temperature: floatPtr(0.3),
		MaxTokens:   100,
		Stop:        []string{"END"},
	}

	resp, err := c.Chat(context.Background(), req)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}

	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q", gotMethod)
	}
	if gotAuth != "Bearer secret" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept = %q", gotAccept)
	}

	if gotBody["model"] != "test-model" {
		t.Errorf("model = %v", gotBody["model"])
	}
	if gotBody["temperature"] != 0.3 || gotBody["max_tokens"] != float64(100) {
		t.Errorf("temperature/max_tokens = %v/%v", gotBody["temperature"], gotBody["max_tokens"])
	}
	if stream, ok := gotBody["stream"]; ok {
		t.Errorf("stream should be omitted for Chat, got %v", stream)
	}
	if stop, ok := gotBody["stop"].([]any); !ok || len(stop) != 1 || stop[0] != "END" {
		t.Errorf("stop = %v", gotBody["stop"])
	}

	msgs, ok := gotBody["messages"].([]any)
	if !ok || len(msgs) != 4 {
		t.Fatalf("messages = %v", gotBody["messages"])
	}
	sys := msgs[0].(map[string]any)
	if sys["role"] != "system" || sys["content"] != "you are helpful" {
		t.Errorf("system message = %v", sys)
	}
	assistant := msgs[2].(map[string]any)
	if assistant["reasoning_content"] != "need weather" {
		t.Errorf("assistant reasoning_content = %v", assistant["reasoning_content"])
	}
	toolCalls := assistant["tool_calls"].([]any)
	if len(toolCalls) != 2 {
		t.Fatalf("tool_calls = %v", toolCalls)
	}
	first := toolCalls[0].(map[string]any)["function"].(map[string]any)
	if first["name"] != "get_weather" || first["arguments"] != `{"city":"Tokyo"}` {
		t.Errorf("first tool call = %v", first)
	}
	second := toolCalls[1].(map[string]any)["function"].(map[string]any)
	if second["arguments"] != "{}" {
		t.Errorf("empty arguments should map to {}, got %v", second["arguments"])
	}
	toolMsg := msgs[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_0" || toolMsg["name"] != "get_weather" {
		t.Errorf("tool message = %v", toolMsg)
	}

	tools := gotBody["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %v", tools)
	}
	noParams := tools[1].(map[string]any)["function"].(map[string]any)
	if _, ok := noParams["parameters"]; !ok {
		t.Errorf("empty tool parameters should get default schema, got %v", noParams)
	}
	choice := gotBody["tool_choice"].(map[string]any)
	if choice["type"] != "function" || choice["function"].(map[string]any)["name"] != "get_weather" {
		t.Errorf("tool_choice = %v", choice)
	}

	if resp.Message.Role != llm.RoleAssistant || resp.Message.Content != "hello" {
		t.Errorf("message = %+v", resp.Message)
	}
	if resp.Message.Reasoning != "think" {
		t.Errorf("reasoning = %q", resp.Message.Reasoning)
	}
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].ID != "call_1" ||
		resp.Message.ToolCalls[0].Name != "get_weather" ||
		string(resp.Message.ToolCalls[0].Arguments) != `{"city":"Paris"}` {
		t.Errorf("tool calls = %+v", resp.Message.ToolCalls)
	}
	if resp.FinishReason != llm.FinishReasonToolCalls {
		t.Errorf("finish reason = %q", resp.FinishReason)
	}
	if resp.Usage != (llm.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15}) {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestChatReasoningFallbackAndContentParts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{
			"choices": [{
				"message": {
					"role": "assistant",
					"content": [{"type": "text", "text": "a"}, {"type": "text", "text": "b"}],
					"reasoning": "alt"
				},
				"finish_reason": "stop"
			}]
		}`)
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	resp, err := c.Chat(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Message.Content != "ab" || resp.Message.Reasoning != "alt" {
		t.Errorf("message = %+v", resp.Message)
	}
	if resp.FinishReason != llm.FinishReasonStop {
		t.Errorf("finish reason = %q", resp.FinishReason)
	}
}

func TestChatHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"message":"too many requests","type":"rate_limit","code":"rate_limit_exceeded"}}`)
	}))
	defer srv.Close()

	c, err := New(Config{Provider: "p", Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Chat(context.Background(), llm.Request{})
	if err == nil {
		t.Fatal("expected error")
	}
	var llmErr *llm.Error
	if !errors.As(err, &llmErr) {
		t.Fatalf("error type = %T", err)
	}
	if llmErr.Provider != "p" || llmErr.Model != "m" {
		t.Errorf("provider/model = %q/%q", llmErr.Provider, llmErr.Model)
	}
	if llmErr.StatusCode != http.StatusTooManyRequests {
		t.Errorf("status = %d", llmErr.StatusCode)
	}
	if llmErr.Code != "rate_limit_exceeded" {
		t.Errorf("code = %q", llmErr.Code)
	}
	if !strings.Contains(llmErr.Error(), "too many requests") {
		t.Errorf("message = %q", llmErr.Error())
	}
}

func TestChatPayloadError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"error":"model not found"}`)
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Chat(context.Background(), llm.Request{})
	if err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatNoChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[]}`)
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := c.Chat(context.Background(), llm.Request{}); err == nil {
		t.Fatal("expected error for empty choices")
	}
}

func TestChatRequestValidation(t *testing.T) {
	cases := []struct {
		name string
		req  llm.Request
	}{
		{
			name: "unknown role",
			req:  llm.Request{Messages: []llm.Message{{Role: "other", Content: "x"}}},
		},
		{
			name: "tool message missing id",
			req:  llm.Request{Messages: []llm.Message{{Role: llm.RoleTool, Content: "x"}}},
		},
		{
			name: "assistant tool call missing id",
			req: llm.Request{Messages: []llm.Message{{
				Role:      llm.RoleAssistant,
				ToolCalls: []llm.ToolCall{{Name: "f"}},
			}}},
		},
		{
			name: "assistant tool call missing name",
			req: llm.Request{Messages: []llm.Message{{
				Role:      llm.RoleAssistant,
				ToolCalls: []llm.ToolCall{{ID: "id"}},
			}}},
		},
		{
			name: "tool missing name",
			req:  llm.Request{Tools: []llm.Tool{{Description: "d"}}},
		},
		{
			name: "tool choice tool missing name",
			req:  llm.Request{ToolChoice: llm.ToolChoice{Mode: llm.ToolChoiceTool}},
		},
		{
			name: "unsupported tool choice mode",
			req:  llm.Request{ToolChoice: llm.ToolChoice{Mode: "bogus"}},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildRequest(tt.req, "m", false); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}

	// 零值 ToolChoice 不发送 tool_choice。
	body, err := buildRequest(llm.Request{ToolChoice: llm.ToolChoice{}}, "m", false)
	if err != nil {
		t.Fatalf("buildRequest: %v", err)
	}
	if body.ToolChoice != nil {
		t.Errorf("zero ToolChoice should be omitted, got %v", body.ToolChoice)
	}
	for _, mode := range []llm.ToolChoiceMode{llm.ToolChoiceAuto, llm.ToolChoiceNone, llm.ToolChoiceRequired} {
		body, err := buildRequest(llm.Request{ToolChoice: llm.ToolChoice{Mode: mode}}, "m", false)
		if err != nil {
			t.Fatalf("buildRequest(%s): %v", mode, err)
		}
		if body.ToolChoice != string(mode) {
			t.Errorf("tool_choice = %v, want %q", body.ToolChoice, mode)
		}
	}
}

func TestStream(t *testing.T) {
	var gotBody map[string]any
	var gotAccept string
	events := []string{
		`data: {"choices":[{"delta":{"role":"assistant","reasoning_content":"think "}}]}`,
		``,
		`: keep-alive`,
		`data: {"choices":[{"delta":{"reasoning_content":"more"}}]}`,
		``,
		`data: {"choices":[{"delta":{"content":"Hello"}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\""}}]}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"get_weather","arguments":":\"Paris\"}"}}]}}]}`,
		``,
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		``,
		`data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`,
		``,
		`data: [DONE]`,
		``,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, strings.Join(events, "\n"))
	}))
	defer srv.Close()

	c, err := New(Config{Model: "stream-model", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.Stream(context.Background(), llm.Request{
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	if gotAccept != "text/event-stream" {
		t.Errorf("Accept = %q", gotAccept)
	}
	if gotBody["stream"] != true {
		t.Errorf("stream = %v", gotBody["stream"])
	}
	so, ok := gotBody["stream_options"].(map[string]any)
	if !ok || so["include_usage"] != true {
		t.Errorf("stream_options = %v", gotBody["stream_options"])
	}

	var got []llm.StreamEvent
	for {
		ev, err := stream.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		got = append(got, ev)
	}

	want := []llm.StreamEvent{
		llm.ReasoningDelta{Text: "think "},
		llm.ReasoningDelta{Text: "more"},
		llm.TextDelta{Text: "Hello"},
		llm.ToolCallDelta{Index: 0, ID: "call_1", Name: "get_weather", ArgumentsDelta: `{"city"`},
		llm.ToolCallDelta{Index: 0, ArgumentsDelta: `:"Paris"}`},
		llm.UsageEvent{Usage: llm.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15}},
		llm.DoneEvent{FinishReason: llm.FinishReasonToolCalls},
	}
	if len(got) != len(want) {
		t.Fatalf("events = %#v\nwant %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}

	// 事件流结束后继续调用仍返回 io.EOF。
	if _, err := stream.Next(); err != io.EOF {
		t.Errorf("Next after EOF = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Errorf("first Close = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Errorf("second Close = %v", err)
	}
}

func TestStreamWithoutDoneSentinel(t *testing.T) {
	body := strings.Join([]string{
		`data: {"choices":[{"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
		``,
	}, "\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.Stream(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	ev, err := stream.Next()
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if ev != (llm.TextDelta{Text: "hi"}) {
		t.Errorf("event = %#v", ev)
	}
	ev, err = stream.Next()
	if err != nil {
		t.Fatalf("Next done: %v", err)
	}
	if ev != (llm.DoneEvent{FinishReason: llm.FinishReasonStop}) {
		t.Errorf("done event = %#v", ev)
	}
	if _, err := stream.Next(); err != io.EOF {
		t.Errorf("Next after done = %v", err)
	}
}

func TestStreamUnexpectedEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.Stream(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	if ev, err := stream.Next(); err != nil || ev != (llm.TextDelta{Text: "partial"}) {
		t.Fatalf("first event = %#v, %v", ev, err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("err = %v, want unexpected EOF", err)
	}
}

func TestStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"invalid api key","type":"invalid_request_error"}}`)
	}))
	defer srv.Close()

	c, err := New(Config{Provider: "p", Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Stream(context.Background(), llm.Request{})
	if err == nil {
		t.Fatal("expected error")
	}
	var llmErr *llm.Error
	if !errors.As(err, &llmErr) {
		t.Fatalf("error type = %T", err)
	}
	if llmErr.StatusCode != http.StatusUnauthorized || llmErr.Code != "invalid_request_error" {
		t.Errorf("llm error = %+v", llmErr)
	}
}

func TestStreamErrorChunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `data: {"error":{"message":"overloaded","code":"server_error"}}`+"\n\n")
	}))
	defer srv.Close()

	c, err := New(Config{Model: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.Stream(context.Background(), llm.Request{})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	_, err = stream.Next()
	if err == nil || !strings.Contains(err.Error(), "overloaded") {
		t.Fatalf("err = %v", err)
	}
	var llmErr *llm.Error
	if !errors.As(err, &llmErr) || llmErr.Code != "server_error" {
		t.Errorf("llm error = %+v", llmErr)
	}
}

func TestNewFromModelInfo(t *testing.T) {
	dir := t.TempDir()
	cfg := `{
		"providers": {
			"local": {
				"name": "Local",
				"api": "openai-completions",
				"baseUrl": "http://localhost:11434/v1",
				"apiKeyEnv": "ORCA_TEST_KEY",
				"timeoutMs": 1500,
				"models": [{"id": "ornith:latest", "name": "ornith"}]
			},
			"other": {
				"api": "anthropic-messages",
				"baseUrl": "http://other",
				"models": [{"id": "claude", "name": "claude"}]
			}
		}
	}`
	path := filepath.Join(dir, provider.FileName)
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	s, err := provider.Load(provider.Options{Paths: []string{path}})
	if err != nil {
		t.Fatalf("provider.Load: %v", err)
	}
	t.Setenv("ORCA_TEST_KEY", "env-key")

	info, ok := s.Get("ornith")
	if !ok {
		t.Fatal("model not found")
	}
	c, err := NewFromModelInfo(info)
	if err != nil {
		t.Fatalf("NewFromModelInfo: %v", err)
	}
	if c.Model() != "ornith:latest" {
		t.Errorf("Model() = %q", c.Model())
	}
	if c.provider != "local" || c.baseURL != "http://localhost:11434/v1" || c.apiKey != "env-key" {
		t.Errorf("client fields = %+v", c)
	}
	if c.httpClient.Timeout != 1500*time.Millisecond {
		t.Errorf("timeout = %s", c.httpClient.Timeout)
	}

	other, ok := s.Get("claude")
	if !ok {
		t.Fatal("claude not found")
	}
	if _, err := NewFromModelInfo(other); err == nil {
		t.Error("expected error for non openai-completions provider")
	}
	if _, err := NewFromModelInfo(provider.ModelInfo{}); err == nil {
		t.Error("expected error for nil provider")
	}
}
