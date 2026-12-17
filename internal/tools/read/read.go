// Package read 实现 tools.Tool 的 read 工具：按行读取工作目录内的文件内容。
package read

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/tools"
)

// ToolName 是 read 工具提供给模型的名称。
const ToolName = "read"

// DefaultLimit 是未指定 limit 时最多返回的行数。
const DefaultLimit = 2000

// maxLineBytes 是单行允许的最大字节数，超过时视为读取失败。
const maxLineBytes = 1 << 20

var parameters = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "要读取的文件路径，相对于工作目录，或位于工作目录内的绝对路径"
    },
    "offset": {
      "type": "integer",
      "minimum": 1,
      "description": "起始行号（从 1 开始），默认 1"
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "description": "最多读取的行数，默认 2000"
    }
  },
  "required": ["path"],
  "additionalProperties": false
}`)

// Config 是创建 read 工具的参数。
type Config struct {
	// Root 是允许读取的根目录，为空表示当前工作目录。
	Root string
}

// Tool 实现 tools.Tool，读取 Root 目录内的文件。
type Tool struct {
	root string
	def  llm.Tool
}

var _ tools.Tool = (*Tool)(nil)

// New 按 Config 创建 read 工具。
func New(cfg Config) (*Tool, error) {
	root := cfg.Root
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("read: get working directory: %w", err)
		}
		root = wd
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("read: resolve root %q: %w", root, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("read: resolve root %q: %w", abs, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("read: stat root %q: %w", real, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("read: root %q is not a directory", real)
	}
	return &Tool{
		root: real,
		def: llm.Tool{
			Name:        ToolName,
			Description: "读取工作目录内的文件内容，可按行范围读取。结果每行前带行号，大文件可用 offset 与 limit 分页读取。",
			Parameters:  parameters,
		},
	}, nil
}

// Definition 返回 read 工具提供给模型的声明。
func (t *Tool) Definition() llm.Tool {
	return t.def
}

// Data 是 read 工具在 tools.Result.Data 中返回的结构化信息。
type Data struct {
	// Path 是调用方传入的文件路径。
	Path string `json:"path"`
	// Offset 是实际起始行号。
	Offset int `json:"offset"`
	// Lines 是本次返回的行数。
	Lines int `json:"lines"`
	// Truncated 表示后面还有未返回的行。
	Truncated bool `json:"truncated"`
}

type arguments struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// Execute 读取 call.Arguments 指定的文件。
func (t *Tool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	if err := ctx.Err(); err != nil {
		return tools.Result{}, canceledError(call, err)
	}

	var args arguments
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return errorResult("参数解析失败：%v", err), nil
	}
	if args.Path == "" {
		return errorResult("path 不能为空"), nil
	}
	offset := args.Offset
	if offset == 0 {
		offset = 1
	}
	if offset < 0 {
		return errorResult("offset 必须大于等于 1"), nil
	}
	limit := args.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 0 {
		return errorResult("limit 必须大于等于 1"), nil
	}

	target, err := t.resolve(args.Path)
	if err != nil {
		switch {
		case errors.Is(err, errOutsideRoot):
			return errorResult("路径 %q 超出允许读取的根目录", args.Path), nil
		case errors.Is(err, os.ErrNotExist):
			return errorResult("文件不存在：%s", args.Path), nil
		default:
			return errorResult("无法读取 %q：%v", args.Path, err), nil
		}
	}

	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errorResult("文件不存在：%s", args.Path), nil
		}
		return errorResult("打开文件失败：%v", err), nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return errorResult("读取文件信息失败：%v", err), nil
	}
	if info.IsDir() {
		return errorResult("%q 是目录，不是文件", args.Path), nil
	}

	var (
		b         strings.Builder
		lineNo    int
		linesRead int
		truncated bool
	)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return tools.Result{}, canceledError(call, err)
		}
		lineNo++
		if lineNo < offset {
			continue
		}
		if linesRead >= limit {
			truncated = true
			break
		}
		b.WriteString(strconv.Itoa(lineNo))
		b.WriteByte('\t')
		b.WriteString(scanner.Text())
		b.WriteByte('\n')
		linesRead++
	}
	if err := scanner.Err(); err != nil {
		return errorResult("读取文件失败：%v", err), nil
	}

	if linesRead == 0 {
		if lineNo == 0 {
			return tools.Result{
				Content: "文件为空",
				Data:    Data{Path: args.Path, Offset: offset},
			}, nil
		}
		return errorResult("offset %d 超出文件范围，文件共 %d 行", offset, lineNo), nil
	}
	if truncated {
		fmt.Fprintf(&b, "\n（已截断：可设置 offset=%d 继续读取）\n", lineNo)
	}
	return tools.Result{
		Content: b.String(),
		Data: Data{
			Path:      args.Path,
			Offset:    offset,
			Lines:     linesRead,
			Truncated: truncated,
		},
	}, nil
}

var errOutsideRoot = errors.New("path outside root")

// resolve 把调用方传入的路径解析为真实路径，并确保它位于 Root 内。
func (t *Tool) resolve(path string) (string, error) {
	if filepath.IsAbs(path) {
		path = filepath.Clean(path)
	} else {
		path = filepath.Join(t.root, path)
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
	return real, nil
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
		Message: "read canceled",
		Err:     err,
	}
}
