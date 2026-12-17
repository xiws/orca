package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/llm/openai"
	"github.com/xiws/orca/internal/settings"
	"github.com/xiws/orca/internal/tools"
	"github.com/xiws/orca/internal/tools/bash"
	"github.com/xiws/orca/internal/tools/registry"
)

func TestErrorFormat(t *testing.T) {
	tests := []struct {
		name string
		err  *llm.Error
		want string
	}{
		{
			name: "empty",
			err:  &llm.Error{},
			want: "llm: unknown error",
		},
		{
			name: "full",
			err: &llm.Error{
				Provider:   "ollama",
				Model:      "ornith",
				StatusCode: 429,
				Code:       "rate_limit",
				Message:    "too many requests",
			},
			want: "llm: ollama ornith status 429 rate_limit: too many requests",
		},
		{
			name: "with cause",
			err: &llm.Error{
				Provider: "deepseek",
				Message:  "request failed",
				Err:      errors.New("connection reset"),
			},
			want: "llm: deepseek: request failed: connection reset",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("boom")
	err := &llm.Error{Message: "failed", Err: cause}
	if !errors.Is(err, cause) {
		t.Fatalf("errors.Is should match wrapped cause")
	}
}

// 编译期断言：所有流事件类型都实现了 StreamEvent。
var (
	_ llm.StreamEvent = llm.TextDelta{}
	_ llm.StreamEvent = llm.ReasoningDelta{}
	_ llm.StreamEvent = llm.ToolCallDelta{}
	_ llm.StreamEvent = llm.UsageEvent{}
	_ llm.StreamEvent = llm.DoneEvent{}
)

// TestRealOrnithHello 使用仓库 .orca/models.json 中配置的 ornith-1.5:9b
// 真实调用本地 Ollama，验证模型能调用 bash 工具执行 echo hello。
func TestRealOrnithHello(t *testing.T) {
	s, err := settings.Load(settings.Options{
		Paths: []string{filepath.Join("..", "..", ".orca")},
	})
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	info, ok := s.Providers().Get("ornith-1.5:9b")
	if !ok {
		t.Fatal("model ornith not found in .orca/models.json")
	}
	if info.Model.ID != "ornith-1.5:9b" {
		t.Fatalf("model id = %q, want ornith-1.5:9b", info.Model.ID)
	}

	client, err := openai.NewFromModelInfo(info)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	bashTool, err := bash.New(bash.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("new bash tool: %v", err)
	}
	reg, err := registry.New(bashTool)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	resp, err := client.Chat(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "请使用 bash 工具执行命令 echo hello，然后告诉我执行结果。"},
		},
		Tools:      reg.Definitions(),
		ToolChoice: llm.ToolChoice{Mode: llm.ToolChoiceRequired},
	})
	if err != nil {
		t.Fatalf("chat with %s: %v", client.Model(), err)
	}
	t.Logf("content=%q reasoning=%q finish=%q usage=%+v toolCalls=%+v",
		resp.Message.Content, resp.Message.Reasoning, resp.FinishReason, resp.Usage, resp.Message.ToolCalls)

	var bashCall *llm.ToolCall
	for i := range resp.Message.ToolCalls {
		tc := &resp.Message.ToolCalls[i]
		if tc.Name == bash.ToolName {
			bashCall = tc
			break
		}
	}
	if bashCall == nil {
		t.Fatalf("tool calls = %+v, want a bash tool call", resp.Message.ToolCalls)
	}

	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(bashCall.Arguments, &args); err != nil {
		t.Fatalf("unmarshal bash arguments %s: %v", bashCall.Arguments, err)
	}
	if !strings.Contains(args.Command, "echo hello") {
		t.Fatalf("bash command = %q, want it to contain echo hello", args.Command)
	}

	result, err := reg.Execute(ctx, tools.Call{
		ID:        bashCall.ID,
		Name:      bashCall.Name,
		Arguments: bashCall.Arguments,
	})
	if err != nil {
		t.Fatalf("execute bash tool: %v", err)
	}
	t.Logf("result content=%q data=%+v isError=%v", result.Content, result.Data, result.IsError)
	if result.IsError {
		t.Fatalf("bash tool failed: %s", result.Content)
	}
	data, ok := result.Data.(bash.Data)
	if !ok {
		t.Fatalf("result data type = %T, want bash.Data", result.Data)
	}
	if strings.TrimSpace(data.Stdout) != "hello" {
		t.Fatalf("stdout = %q, want hello", data.Stdout)
	}
}
