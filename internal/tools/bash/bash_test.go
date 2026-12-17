package bash_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiws/orca/internal/tools"
	"github.com/xiws/orca/internal/tools/bash"
)

func newTool(t *testing.T, cfg bash.Config) *bash.Tool {
	t.Helper()
	tool, err := bash.New(cfg)
	if err != nil {
		t.Fatalf("bash.New: %v", err)
	}
	return tool
}

func executeRaw(t *testing.T, tool *bash.Tool, args string) tools.Result {
	t.Helper()
	res, err := tool.Execute(context.Background(), tools.Call{
		ID:        "call-1",
		Name:      bash.ToolName,
		Arguments: json.RawMessage(args),
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return res
}

func execute(t *testing.T, tool *bash.Tool, args map[string]any) tools.Result {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal arguments: %v", err)
	}
	return executeRaw(t, tool, string(b))
}

func resultData(t *testing.T, res tools.Result) bash.Data {
	t.Helper()
	data, ok := res.Data.(bash.Data)
	if !ok {
		t.Fatalf("Result.Data = %T, want bash.Data", res.Data)
	}
	return data
}

func realPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("eval symlinks %s: %v", path, err)
	}
	return real
}

func TestDefinition(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})
	def := tool.Definition()
	if def.Name != bash.ToolName {
		t.Fatalf("Definition.Name = %q, want %q", def.Name, bash.ToolName)
	}
	var schema struct {
		Type       string                     `json:"type"`
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(def.Parameters, &schema); err != nil {
		t.Fatalf("unmarshal parameters: %v", err)
	}
	if schema.Type != "object" {
		t.Fatalf("schema type = %q, want object", schema.Type)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "command" {
		t.Fatalf("required = %v, want [command]", schema.Required)
	}
	for _, key := range []string{"command", "workdir", "timeout_ms"} {
		if _, ok := schema.Properties[key]; !ok {
			t.Fatalf("schema missing property %q", key)
		}
	}
}

func TestExecuteEcho(t *testing.T) {
	root := t.TempDir()
	tool := newTool(t, bash.Config{Root: root})

	res := execute(t, tool, map[string]any{"command": "printf 'hello\\nworld\\n'"})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if want := "hello\nworld\n"; res.Content != want {
		t.Fatalf("Content = %q, want %q", res.Content, want)
	}
	data := resultData(t, res)
	if data.Command != "printf 'hello\\nworld\\n'" {
		t.Fatalf("Data.Command = %q", data.Command)
	}
	if data.ExitCode != 0 || data.TimedOut || data.Truncated {
		t.Fatalf("Data = %+v", data)
	}
	if data.Stdout != "hello\nworld\n" || data.Stderr != "" {
		t.Fatalf("Data = %+v", data)
	}
	if want := realPath(t, root); data.Workdir != want {
		t.Fatalf("Data.Workdir = %q, want %q", data.Workdir, want)
	}
}

func TestExecuteEmptyOutput(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	res := execute(t, tool, map[string]any{"command": "true"})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if res.Content != "命令执行成功（无输出）" {
		t.Fatalf("Content = %q", res.Content)
	}
	data := resultData(t, res)
	if data.ExitCode != 0 || data.Stdout != "" || data.Stderr != "" {
		t.Fatalf("Data = %+v", data)
	}
}

func TestExecuteStderrAndExitCode(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	res := execute(t, tool, map[string]any{"command": "echo out; echo err >&2; exit 3"})
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	data := resultData(t, res)
	if data.ExitCode != 3 {
		t.Fatalf("Data.ExitCode = %d, want 3", data.ExitCode)
	}
	if data.Stdout != "out\n" || data.Stderr != "err\n" {
		t.Fatalf("Data = %+v", data)
	}
	for _, want := range []string{"out", "[stderr]", "err", "退出码: 3"} {
		if !strings.Contains(res.Content, want) {
			t.Fatalf("Content = %q, want contains %q", res.Content, want)
		}
	}
}

func TestExecuteWorkdir(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	tool := newTool(t, bash.Config{Root: root})

	// 默认使用根目录。
	res := execute(t, tool, map[string]any{"command": "pwd"})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if got, want := strings.TrimSpace(res.Content), realPath(t, root); got != want {
		t.Fatalf("pwd = %q, want %q", got, want)
	}

	// 相对路径 workdir。
	res = execute(t, tool, map[string]any{"command": "pwd", "workdir": "sub"})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	wantSub := realPath(t, sub)
	if got := strings.TrimSpace(res.Content); got != wantSub {
		t.Fatalf("pwd = %q, want %q", got, wantSub)
	}
	if data := resultData(t, res); data.Workdir != wantSub {
		t.Fatalf("Data.Workdir = %q, want %q", data.Workdir, wantSub)
	}

	// 根目录内的绝对路径 workdir。
	res = execute(t, tool, map[string]any{"command": "pwd", "workdir": sub})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if got := strings.TrimSpace(res.Content); got != wantSub {
		t.Fatalf("pwd = %q, want %q", got, wantSub)
	}
}

func TestExecuteWorkdirOutsideRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	tool := newTool(t, bash.Config{Root: root})

	res := execute(t, tool, map[string]any{"command": "pwd", "workdir": ".."})
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "超出") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestExecuteWorkdirInvalid(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	tool := newTool(t, bash.Config{Root: root})

	res := execute(t, tool, map[string]any{"command": "pwd", "workdir": "missing"})
	if !res.IsError || !strings.Contains(res.Content, "不存在") {
		t.Fatalf("missing workdir result = %+v", res)
	}

	res = execute(t, tool, map[string]any{"command": "pwd", "workdir": "file.txt"})
	if !res.IsError || !strings.Contains(res.Content, "不是目录") {
		t.Fatalf("file workdir result = %+v", res)
	}
}

func TestExecuteTimeout(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	start := time.Now()
	res := execute(t, tool, map[string]any{
		"command":    "echo start; sleep 5; echo done",
		"timeout_ms": 100,
	})
	elapsed := time.Since(start)

	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	data := resultData(t, res)
	if !data.TimedOut {
		t.Fatalf("Data.TimedOut = false, data = %+v", data)
	}
	if !strings.Contains(res.Content, "超时") {
		t.Fatalf("Content = %q", res.Content)
	}
	if strings.Contains(res.Content, "done") {
		t.Fatalf("Content should not contain output after timeout: %q", res.Content)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("timeout took %s, want < 3s", elapsed)
	}
}

func TestExecuteTruncatedOutput(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir(), MaxOutputBytes: 8})

	res := execute(t, tool, map[string]any{"command": "printf '0123456789abcdef'"})
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	data := resultData(t, res)
	if !data.Truncated {
		t.Fatalf("Data.Truncated = false")
	}
	if data.Stdout != "01234567" {
		t.Fatalf("Data.Stdout = %q, want %q", data.Stdout, "01234567")
	}
	if !strings.Contains(res.Content, "截断") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestExecuteTruncatedUTF8(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir(), MaxOutputBytes: 4})

	res := execute(t, tool, map[string]any{"command": "printf '你好'"})
	data := resultData(t, res)
	if !data.Truncated {
		t.Fatalf("Data.Truncated = false")
	}
	if data.Stdout != "你" {
		t.Fatalf("Data.Stdout = %q, want %q", data.Stdout, "你")
	}
}

func TestExecuteKilledBySignal(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	res := execute(t, tool, map[string]any{"command": "kill -9 $$"})
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	data := resultData(t, res)
	if data.ExitCode != -1 {
		t.Fatalf("Data.ExitCode = %d, want -1", data.ExitCode)
	}
	if !strings.Contains(res.Content, "信号") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestExecuteInvalidArguments(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	tests := []struct {
		name string
		args string
		want string
	}{
		{name: "malformed", args: `not json`, want: "参数解析失败"},
		{name: "empty command", args: `{}`, want: "command 不能为空"},
		{name: "blank command", args: `{"command":"   "}`, want: "command 不能为空"},
		{name: "negative timeout", args: `{"command":"true","timeout_ms":-1}`, want: "timeout_ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := executeRaw(t, tool, tt.args)
			if !res.IsError {
				t.Fatalf("expected error result, got %q", res.Content)
			}
			if !strings.Contains(res.Content, tt.want) {
				t.Fatalf("Content = %q, want contains %q", res.Content, tt.want)
			}
		})
	}
}

func TestExecuteCanceledBeforeStart(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tool.Execute(ctx, tools.Call{
		ID:        "call-9",
		Name:      bash.ToolName,
		Arguments: json.RawMessage(`{"command":"echo hi"}`),
	})
	if err == nil {
		t.Fatal("expected error for canceled context")
	}
	var toolErr *tools.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("error = %T, want *tools.Error", err)
	}
	if toolErr.CallID != "call-9" || toolErr.Tool != bash.ToolName || toolErr.Code != "canceled" {
		t.Fatalf("tools.Error = %+v", toolErr)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false")
	}
}

func TestExecuteCanceledDuringRun(t *testing.T) {
	tool := newTool(t, bash.Config{Root: t.TempDir()})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := tool.Execute(ctx, tools.Call{
		ID:        "call-10",
		Name:      bash.ToolName,
		Arguments: json.RawMessage(`{"command":"echo start; sleep 5; echo done"}`),
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected error for canceled context")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	var toolErr *tools.Error
	if !errors.As(err, &toolErr) || toolErr.Code != "canceled" {
		t.Fatalf("error = %v, want *tools.Error with code canceled", err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("canceled run took %s, want < 3s", elapsed)
	}
}

func TestNewInvalidRoot(t *testing.T) {
	if _, err := bash.New(bash.Config{Root: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("expected error for missing root")
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := bash.New(bash.Config{Root: file}); err == nil {
		t.Fatal("expected error for non-directory root")
	}
}
