// Package registry 提供 tools.Registry 的内存实现。
//
// Registry 按工具声明中的名称注册、查找、列出并调度工具执行，
// 保证工具名唯一且并发安全。Registry 的零值可以直接使用。
package registry

import (
	"context"
	"errors"
	"sync"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/tools"
)

// Registry 是 tools.Registry 的并发安全内存实现。
// 工具按注册顺序保存，List 与 Definitions 返回同样的顺序。
type Registry struct {
	mu    sync.RWMutex
	tools map[string]tools.Tool
	order []string
}

var _ tools.Registry = (*Registry)(nil)

// New 创建 Registry 并依次注册给定的工具。
// 任意工具注册失败时返回错误，且不返回部分构造的 Registry。
func New(ts ...tools.Tool) (*Registry, error) {
	r := &Registry{}
	for _, t := range ts {
		if err := r.Register(t); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Register 注册一个工具。
// 工具为 nil、声明名称为空或与已注册工具重名时返回 *tools.Error。
func (r *Registry) Register(tool tools.Tool) error {
	if tool == nil {
		return &tools.Error{
			Code:    "invalid_tool",
			Message: "cannot register nil tool",
		}
	}
	name := tool.Definition().Name
	if name == "" {
		return &tools.Error{
			Code:    "invalid_tool",
			Message: "tool name is empty",
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tools == nil {
		r.tools = make(map[string]tools.Tool)
	}
	if _, exists := r.tools[name]; exists {
		return &tools.Error{
			Tool:    name,
			Code:    "duplicate",
			Message: "tool already registered",
		}
	}
	r.tools[name] = tool
	r.order = append(r.order, name)
	return nil
}

// Get 按名称查找工具。
func (r *Registry) Get(name string) (tools.Tool, bool) {
	r.mu.RLock()
	tool, ok := r.tools[name]
	r.mu.RUnlock()
	return tool, ok
}

// List 返回所有已注册工具的快照，顺序与注册顺序一致。
func (r *Registry) List() []tools.Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]tools.Tool, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.tools[name])
	}
	return out
}

// Definitions 返回所有已注册工具提供给模型的声明，顺序与 List 一致。
func (r *Registry) Definitions() []llm.Tool {
	list := r.List()
	out := make([]llm.Tool, 0, len(list))
	for _, tool := range list {
		out = append(out, tool.Definition())
	}
	return out
}

// Execute 按 call.Name 查找工具并执行。
// 工具不存在时返回 *tools.Error（Code 为 "not_found"）；
// 工具执行返回的 error 会映射为 *tools.Error（Code 为 "execution"）。
func (r *Registry) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	tool, ok := r.Get(call.Name)
	if !ok {
		return tools.Result{}, &tools.Error{
			Tool:    call.Name,
			CallID:  call.ID,
			Code:    "not_found",
			Message: "tool not found",
		}
	}
	res, err := tool.Execute(ctx, call)
	if err != nil {
		return tools.Result{}, wrapExecuteError(call, err)
	}
	return res, nil
}

// wrapExecuteError 把工具执行返回的错误映射为 *tools.Error，
// 已有的 *tools.Error 只补齐缺失字段，避免重复包装。
func wrapExecuteError(call tools.Call, err error) error {
	var toolErr *tools.Error
	if errors.As(err, &toolErr) {
		merged := *toolErr
		if merged.Tool == "" {
			merged.Tool = call.Name
		}
		if merged.CallID == "" {
			merged.CallID = call.ID
		}
		if merged.Code == "" {
			merged.Code = "execution"
		}
		return &merged
	}
	return &tools.Error{
		Tool:    call.Name,
		CallID:  call.ID,
		Code:    "execution",
		Message: "execute failed",
		Err:     err,
	}
}
