// Package bash 实现 tools.Tool 的 bash 工具：通过 bash -c 执行命令行。
//
// 工具返回 stdout、stderr 与退出码，支持指定工作目录与超时时间，
// 并对输出大小做上限截断，避免超长输出失控。
// 注意：工作目录限制只约束 workdir 参数，命令本身并不是安全沙箱。
package bash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/tools"
)

// ToolName 是 bash 工具提供给模型的名称。
const ToolName = "bash"

// DefaultTimeout 是未指定 timeout_ms 时的默认超时时间。
const DefaultTimeout = 120 * time.Second

// DefaultMaxOutputBytes 是未指定输出上限时 stdout / stderr 各自最多保留的字节数。
const DefaultMaxOutputBytes = 256 << 10

// waitDelay 是进程被终止或退出后等待输出管道关闭的最长时间。
// 用于避免后台子进程持有管道导致命令一直不返回。
const waitDelay = 2 * time.Second

var parameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "command": {
      "type": "string",
      "description": "要执行的命令行，通过 bash -c 运行"
    },
    "workdir": {
      "type": "string",
      "description": "命令的工作目录，相对于工作目录，或位于工作目录内的绝对路径，默认使用工作目录本身"
    },
    "timeout_ms": {
      "type": "integer",
      "minimum": 1,
      "description": "命令超时时间（毫秒），默认 120000"
    }
  },
  "required": ["command"],
  "additionalProperties": false
}`)

// Config 是创建 bash 工具的参数。
type Config struct {
	// Root 是命令的默认工作目录，也是 workdir 允许的范围，为空表示当前工作目录。
	Root string
	// DefaultTimeout 是未指定 timeout_ms 时的超时时间，<=0 使用 DefaultTimeout。
	DefaultTimeout time.Duration
	// MaxOutputBytes 是 stdout / stderr 各自最多保留的字节数，<=0 使用 DefaultMaxOutputBytes。
	MaxOutputBytes int
}

// Tool 实现 tools.Tool，在 Root 目录内执行 bash 命令。
type Tool struct {
	root           string
	defaultTimeout time.Duration
	maxOutputBytes int
	def            llm.Tool
}

var _ tools.Tool = (*Tool)(nil)

// New 按 Config 创建 bash 工具。
func New(cfg Config) (*Tool, error) {
	root := cfg.Root
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("bash: get working directory: %w", err)
		}
		root = wd
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("bash: resolve root %q: %w", root, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("bash: resolve root %q: %w", abs, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("bash: stat root %q: %w", real, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("bash: root %q is not a directory", real)
	}
	timeout := cfg.DefaultTimeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxOutput := cfg.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = DefaultMaxOutputBytes
	}
	return &Tool{
		root:           real,
		defaultTimeout: timeout,
		maxOutputBytes: maxOutput,
		def: llm.Tool{
			Name:        ToolName,
			Description: "在工作目录中通过 bash -c 执行命令行，返回标准输出、标准错误与退出码。支持指定工作目录与超时时间；非零退出码、超时或输出截断会在结果中标记。",
			Parameters:  parameters,
		},
	}, nil
}

// Definition 返回 bash 工具提供给模型的声明。
func (t *Tool) Definition() llm.Tool {
	return t.def
}

// Data 是 bash 工具在 tools.Result.Data 中返回的结构化信息。
type Data struct {
	// Command 是调用方传入的命令行。
	Command string `json:"command"`
	// Workdir 是实际执行命令的工作目录。
	Workdir string `json:"workdir"`
	// ExitCode 是命令退出码，被信号终止时为 -1。
	ExitCode int `json:"exit_code"`
	// Stdout 是标准输出，可能因超过上限被截断。
	Stdout string `json:"stdout"`
	// Stderr 是标准错误，可能因超过上限被截断。
	Stderr string `json:"stderr"`
	// TimedOut 表示命令因超时被终止。
	TimedOut bool `json:"timed_out"`
	// Truncated 表示 stdout 或 stderr 被截断。
	Truncated bool `json:"truncated"`
}

type arguments struct {
	Command   string `json:"command"`
	Workdir   string `json:"workdir"`
	TimeoutMS int    `json:"timeout_ms"`
}

// Execute 执行 call.Arguments 指定的命令行。
func (t *Tool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	if err := ctx.Err(); err != nil {
		return tools.Result{}, canceledError(call, err)
	}

	var args arguments
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return errorResult("参数解析失败：%v", err), nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return errorResult("command 不能为空"), nil
	}
	if args.TimeoutMS < 0 {
		return errorResult("timeout_ms 必须大于等于 1"), nil
	}
	timeout := t.defaultTimeout
	if args.TimeoutMS > 0 {
		timeout = time.Duration(args.TimeoutMS) * time.Millisecond
	}

	workdir, err := t.resolveWorkdir(args.Workdir)
	if err != nil {
		switch {
		case errors.Is(err, errOutsideRoot):
			return errorResult("工作目录 %q 超出允许的根目录", args.Workdir), nil
		case errors.Is(err, os.ErrNotExist):
			return errorResult("工作目录不存在：%s", args.Workdir), nil
		case errors.Is(err, errNotDir):
			return errorResult("%q 不是目录", args.Workdir), nil
		default:
			return errorResult("无法使用工作目录 %q：%v", args.Workdir, err), nil
		}
	}

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout := &limitBuffer{limit: t.maxOutputBytes}
	stderr := &limitBuffer{limit: t.maxOutputBytes}

	cmd := exec.CommandContext(execCtx, "bash", "-c", args.Command)
	cmd.Dir = workdir
	cmd.Env = environment(workdir)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay
	configureProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return tools.Result{}, canceledError(call, ctxErr)
		}
		return errorResult("启动命令失败：%v", err), nil
	}

	waitErr := cmd.Wait()

	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}
	timedOut := ctx.Err() == nil && execCtx.Err() == context.DeadlineExceeded && waitErr != nil
	if waitErr != nil && ctx.Err() != nil {
		return tools.Result{}, canceledError(call, ctx.Err())
	}
	if waitErr != nil && cmd.ProcessState == nil {
		return errorResult("执行命令失败：%v", waitErr), nil
	}

	stdoutStr := stdout.String()
	stderrStr := stderr.String()
	truncated := stdout.truncated || stderr.truncated

	content := formatContent(stdoutStr, stderrStr, exitCode, timedOut, timeout, truncated, t.maxOutputBytes)
	return tools.Result{
		Content: content,
		Data: Data{
			Command:   args.Command,
			Workdir:   workdir,
			ExitCode:  exitCode,
			Stdout:    stdoutStr,
			Stderr:    stderrStr,
			TimedOut:  timedOut,
			Truncated: truncated,
		},
		IsError: timedOut || exitCode != 0,
	}, nil
}

var (
	errOutsideRoot = errors.New("path outside root")
	errNotDir      = errors.New("not a directory")
)

// resolveWorkdir 把调用方传入的工作目录解析为真实路径，并确保它位于 Root 内且为目录。
func (t *Tool) resolveWorkdir(dir string) (string, error) {
	if dir == "" {
		return t.root, nil
	}
	var path string
	if filepath.IsAbs(dir) {
		path = filepath.Clean(dir)
	} else {
		path = filepath.Join(t.root, dir)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(t.root, real)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errOutsideRoot
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errNotDir
	}
	return real, nil
}

// environment 继承当前进程的环境变量，并把 PWD 更新为实际工作目录。
func environment(workdir string) []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, "PWD=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PWD="+workdir)
}

// formatContent 把命令输出与状态说明拼装为回传给模型的文本。
func formatContent(stdout, stderr string, exitCode int, timedOut bool, timeout time.Duration, truncated bool, maxBytes int) string {
	var b strings.Builder
	if stdout != "" {
		b.WriteString(stdout)
		if !strings.HasSuffix(stdout, "\n") {
			b.WriteByte('\n')
		}
	}
	if stderr != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("[stderr]\n")
		b.WriteString(stderr)
		if !strings.HasSuffix(stderr, "\n") {
			b.WriteByte('\n')
		}
	}

	notes := make([]string, 0, 3)
	switch {
	case timedOut:
		notes = append(notes, fmt.Sprintf("命令超时（超过 %s），已终止", timeout))
	case exitCode != 0:
		if exitCode < 0 {
			notes = append(notes, "命令被信号终止")
		} else {
			notes = append(notes, fmt.Sprintf("退出码: %d", exitCode))
		}
	}
	if truncated {
		notes = append(notes, fmt.Sprintf("输出已截断，stdout/stderr 各最多保留前 %d 字节", maxBytes))
	}
	if len(notes) > 0 {
		b.WriteString("（")
		b.WriteString(strings.Join(notes, "；"))
		b.WriteString("）\n")
	}
	if b.Len() == 0 {
		return "命令执行成功（无输出）"
	}
	return b.String()
}

// limitBuffer 是最多保留 limit 字节的写入缓冲，超出部分被丢弃并标记 truncated。
type limitBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitBuffer) Write(p []byte) (int, error) {
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) <= remain {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:remain])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

// String 返回缓冲中的文本；发生截断时去掉末尾不完整的多字节字符。
func (b *limitBuffer) String() string {
	data := b.buf.Bytes()
	if b.truncated {
		data = trimPartialRune(data)
	}
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

// trimPartialRune 去掉末尾因字节截断产生的不完整 UTF-8 序列。
func trimPartialRune(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return b
}

func errorResult(format string, args ...any) tools.Result {
	return tools.Result{
		Content: fmt.Sprintf(format, args...),
		IsError: true,
	}
}

func canceledError(call tools.Call, err error) error {
	return &tools.Error{
		Tool:    ToolName,
		CallID:  call.ID,
		Code:    "canceled",
		Message: "bash canceled",
		Err:     err,
	}
}
