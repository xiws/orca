package llm_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/llm/openai"
	"github.com/xiws/orca/internal/settings"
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
// 真实调用本地 Ollama，验证模型能返回 hello。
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

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	resp, err := client.Chat(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "只回复 hello，不要输出其他内容。"},
		},
	})
	if err != nil {
		t.Fatalf("chat with %s: %v", client.Model(), err)
	}
	t.Logf("content=%q reasoning=%q finish=%q usage=%+v",
		resp.Message.Content, resp.Message.Reasoning, resp.FinishReason, resp.Usage)
	if !strings.Contains(strings.ToLower(resp.Message.Content), "hello") {
		t.Fatalf("content = %q, want it to contain hello", resp.Message.Content)
	}
}
