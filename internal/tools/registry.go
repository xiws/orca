package tools

import (
	"context"

	"github.com/xiws/orca/internal/llm"
)

// Registry 是工具集合的抽象入口，负责工具的注册、查找与执行调度。
// 具体实现负责工具名唯一性、并发安全等细节。
type Registry interface {
	// Register 注册一个工具，工具名为空或重复时返回错误。
	Register(tool Tool) error
	// Get 按名称查找工具。
	Get(name string) (Tool, bool)
	// List 返回所有已注册工具的快照。
	List() []Tool
	// Definitions 返回所有已注册工具提供给模型的声明，顺序与 List 一致。
	Definitions() []llm.Tool
	// Execute 按 call.Name 查找工具并执行，工具不存在时返回 *Error。
	Execute(ctx context.Context, call Call) (Result, error)
}
