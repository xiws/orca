// Package settings 定义 Orca 的设置抽象。
//
// Settings 聚合各领域设置（Provider、Tool、Skills、MCP 等）。
// 当前只提供 Provider，其余领域可沿着同样的方式扩展。
//
// 配置按优先级分层叠加：Options.Paths 的索引越大优先级越高（0 < 1 < 2）。
// 典型用法是 home 目录下的全局配置在前，项目目录下的配置在后：
// 项目设置覆盖 home 设置，项目未设置时使用 home 设置，
// 两者都未设置时使用系统默认值。
package settings

import (
	"fmt"
	"path/filepath"

	"github.com/xiws/orca/internal/settings/provider"
	"github.com/xiws/orca/pkg/serialize"
)

// DefaultDir 是未指定 Paths 时使用的默认设置根目录。
const DefaultDir = ".orca"

// Settings 是设置集合的抽象入口。
type Settings interface {
	Providers() provider.Settings
}

// Options 是加载 Settings 的参数。
type Options struct {
	// Paths 是设置根目录列表，按优先级从低到高排列：
	// 索引越大优先级越高（0 < 1 < 2）。
	// 例如 []string{filepath.Join(home, ".orca"), filepath.Join(project, ".orca")}。
	// 为空时使用 []string{DefaultDir}。
	Paths []string
	// Loader 负责底层配置文件的读写，默认使用 JSON Registry。
	Loader serialize.Loader
}

type fileSettings struct {
	providers provider.Settings
}

// Load 按优先级从低到高加载 Paths 中的全部设置。
func Load(opts Options) (Settings, error) {
	dirs := opts.Paths
	if len(dirs) == 0 {
		dirs = []string{DefaultDir}
	}
	paths := make([]string, 0, len(dirs))
	for i, dir := range dirs {
		if dir == "" {
			return nil, fmt.Errorf("settings: empty path at index %d", i)
		}
		paths = append(paths, filepath.Join(dir, provider.FileName))
	}
	loader := opts.Loader
	if loader == nil {
		loader = serialize.NewDefaultRegistry()
	}

	providers, err := provider.Load(provider.Options{
		Paths:  paths,
		Loader: loader,
	})
	if err != nil {
		return nil, fmt.Errorf("settings: load providers: %w", err)
	}
	return &fileSettings{providers: providers}, nil
}

func (s *fileSettings) Providers() provider.Settings {
	return s.providers
}
