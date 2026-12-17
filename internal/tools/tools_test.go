package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiws/orca/internal/tools"
	"github.com/xiws/orca/internal/tools/read"
)

func TestErrorFormat(t *testing.T) {
	tests := []struct {
		name string
		err  *tools.Error
		want string
	}{
		{
			name: "empty",
			err:  &tools.Error{},
			want: "tools: unknown error",
		},
		{
			name: "full",
			err: &tools.Error{
				Tool:    "add_task",
				CallID:  "call-1",
				Code:    "invalid_arguments",
				Message: "title is required",
			},
			want: "tools: add_task call-1 invalid_arguments: title is required",
		},
		{
			name: "with cause",
			err: &tools.Error{
				Tool:    "add_task",
				Message: "execute failed",
				Err:     errors.New("boom"),
			},
			want: "tools: add_task: execute failed: boom",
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
	err := &tools.Error{Message: "failed", Err: cause}
	if !errors.Is(err, cause) {
		t.Fatalf("errors.Is should match wrapped cause")
	}
}

// TestDebugReadToolLoop 把 tools 抽象与具体的 read 工具串起来持续调用，
// 用于调试执行链路。默认持续 5 秒，可用 DEBUG_READ_LOOP_SECONDS 调整。
func TestDebugReadToolLoop(t *testing.T) {
	root := t.TempDir()
	const fileName = "debug.txt"
	if err := os.WriteFile(filepath.Join(root, fileName), []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatalf("write debug file: %v", err)
	}

	readTool, err := read.New(read.Config{Root: root})
	if err != nil {
		t.Fatalf("read.New: %v", err)
	}

	// 通过 tools.Tool 抽象调用具体工具。
	var tool tools.Tool = readTool
	def := tool.Definition()
	t.Logf("definition: name=%s description=%s parameters=%s",
		def.Name, def.Description, string(def.Parameters))

	duration := 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()

	args, err := json.Marshal(map[string]any{"path": fileName})
	if err != nil {
		t.Fatalf("marshal arguments: %v", err)
	}

	for i := 0; ; i++ {
		if ctx.Err() != nil {
			t.Logf("loop finished after %d calls: %v", i, ctx.Err())
			return
		}
		res, err := tool.Execute(ctx, tools.Call{
			ID:        fmt.Sprintf("debug-call-%d", i),
			Name:      def.Name,
			Arguments: json.RawMessage(args),
		})
		if err != nil {
			if ctx.Err() != nil {
				t.Logf("loop finished after %d calls: %v", i, err)
				return
			}
			t.Fatalf("call #%d: %v", i, err)
		}
		if res.IsError {
			t.Fatalf("call #%d returned error result: %s", i, res.Content)
		}
		if i < 3 || i%1000 == 0 {
			t.Logf("call #%d result: data=%+v content=%q", i, res.Data, res.Content)
		}
	}
}
