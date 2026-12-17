package read_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiws/orca/internal/tools"
	"github.com/xiws/orca/internal/tools/read"
)

func newTool(t *testing.T, root string) *read.Tool {
	t.Helper()
	tool, err := read.New(read.Config{Root: root})
	if err != nil {
		t.Fatalf("read.New: %v", err)
	}
	return tool
}

func execute(t *testing.T, tool *read.Tool, args string) tools.Result {
	t.Helper()
	res, err := tool.Execute(context.Background(), tools.Call{
		ID:        "call-1",
		Name:      read.ToolName,
		Arguments: json.RawMessage(args),
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return res
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func resultData(t *testing.T, res tools.Result) read.Data {
	t.Helper()
	data, ok := res.Data.(read.Data)
	if !ok {
		t.Fatalf("Result.Data = %T, want read.Data", res.Data)
	}
	return data
}

func TestDefinition(t *testing.T) {
	tool := newTool(t, t.TempDir())
	def := tool.Definition()
	if def.Name != read.ToolName {
		t.Fatalf("Definition.Name = %q, want %q", def.Name, read.ToolName)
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
	if len(schema.Required) != 1 || schema.Required[0] != "path" {
		t.Fatalf("required = %v, want [path]", schema.Required)
	}
	for _, key := range []string{"path", "offset", "limit"} {
		if _, ok := schema.Properties[key]; !ok {
			t.Fatalf("schema missing property %q", key)
		}
	}
}

func TestReadFull(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "line1\nline2\nline3\n")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"a.txt"}`)
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	want := "1\tline1\n2\tline2\n3\tline3\n"
	if res.Content != want {
		t.Fatalf("Content = %q, want %q", res.Content, want)
	}
	data := resultData(t, res)
	if data.Path != "a.txt" || data.Offset != 1 || data.Lines != 3 || data.Truncated {
		t.Fatalf("Data = %+v", data)
	}
}

func TestReadWithoutTrailingNewline(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "line1\nline2")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"a.txt"}`)
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if want := "1\tline1\n2\tline2\n"; res.Content != want {
		t.Fatalf("Content = %q, want %q", res.Content, want)
	}
}

func TestReadRangeTruncated(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "1\n2\n3\n4\n5\n")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"a.txt","offset":2,"limit":2}`)
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if !strings.HasPrefix(res.Content, "2\t2\n3\t3\n") {
		t.Fatalf("Content = %q", res.Content)
	}
	if !strings.Contains(res.Content, "offset=4") {
		t.Fatalf("Content should hint next offset: %q", res.Content)
	}
	data := resultData(t, res)
	if data.Offset != 2 || data.Lines != 2 || !data.Truncated {
		t.Fatalf("Data = %+v", data)
	}
}

func TestReadRangeAtEOFNotTruncated(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "1\n2\n3\n4\n5\n")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"a.txt","offset":4,"limit":2}`)
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if want := "4\t4\n5\t5\n"; res.Content != want {
		t.Fatalf("Content = %q, want %q", res.Content, want)
	}
	data := resultData(t, res)
	if data.Offset != 4 || data.Lines != 2 || data.Truncated {
		t.Fatalf("Data = %+v", data)
	}
}

func TestReadEmptyFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "empty.txt"), "")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"empty.txt"}`)
	if res.IsError {
		t.Fatalf("unexpected error result: %q", res.Content)
	}
	if res.Content != "文件为空" {
		t.Fatalf("Content = %q", res.Content)
	}
	if data := resultData(t, res); data.Lines != 0 {
		t.Fatalf("Data = %+v", data)
	}
}

func TestReadOffsetBeyondEOF(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "1\n2\n3\n")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"a.txt","offset":10}`)
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "3") {
		t.Fatalf("Content should report total lines: %q", res.Content)
	}
}

func TestReadMissingFile(t *testing.T) {
	tool := newTool(t, t.TempDir())
	res := execute(t, tool, `{"path":"nope.txt"}`)
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "不存在") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestReadDirectory(t *testing.T) {
	tool := newTool(t, t.TempDir())
	res := execute(t, tool, `{"path":"."}`)
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "目录") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestReadOutsideRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(parent, "outside.txt"), "secret\n")
	writeFile(t, filepath.Join(parent, "root", "inside.txt"), "ok\n")
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"../outside.txt"}`)
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "超出") {
		t.Fatalf("Content = %q", res.Content)
	}

	// 根目录内的绝对路径应允许读取。
	abs := filepath.Join(root, "inside.txt")
	res = execute(t, tool, `{"path":`+mustJSON(abs)+`}`)
	if res.IsError {
		t.Fatalf("unexpected error result for absolute path: %q", res.Content)
	}
}

func TestReadSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(parent, "outside.txt"), "secret\n")
	if err := os.Symlink(filepath.Join(parent, "outside.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	tool := newTool(t, root)

	res := execute(t, tool, `{"path":"link.txt"}`)
	if !res.IsError {
		t.Fatalf("expected error result, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "超出") {
		t.Fatalf("Content = %q", res.Content)
	}
}

func TestReadInvalidArguments(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "line\n")
	tool := newTool(t, root)

	tests := []struct {
		name string
		args string
		want string
	}{
		{name: "malformed", args: `not json`, want: "参数解析失败"},
		{name: "empty path", args: `{}`, want: "path 不能为空"},
		{name: "negative offset", args: `{"path":"a.txt","offset":-1}`, want: "offset"},
		{name: "negative limit", args: `{"path":"a.txt","limit":-1}`, want: "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := execute(t, tool, tt.args)
			if !res.IsError {
				t.Fatalf("expected error result, got %q", res.Content)
			}
			if !strings.Contains(res.Content, tt.want) {
				t.Fatalf("Content = %q, want contains %q", res.Content, tt.want)
			}
		})
	}
}

func TestExecuteCanceled(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "line\n")
	tool := newTool(t, root)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tool.Execute(ctx, tools.Call{
		ID:        "call-9",
		Name:      read.ToolName,
		Arguments: json.RawMessage(`{"path":"a.txt"}`),
	})
	if err == nil {
		t.Fatal("expected error for canceled context")
	}
	var toolErr *tools.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("error = %T, want *tools.Error", err)
	}
	if toolErr.CallID != "call-9" || toolErr.Tool != read.ToolName {
		t.Fatalf("tools.Error = %+v", toolErr)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false")
	}
}

func TestNewInvalidRoot(t *testing.T) {
	if _, err := read.New(read.Config{Root: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("expected error for missing root")
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	writeFile(t, file, "x")
	if _, err := read.New(read.Config{Root: file}); err == nil {
		t.Fatal("expected error for non-directory root")
	}
}

func mustJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}
