package provider

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/xiws/orca/pkg/serialize"
)

// fileConfig 对应 models.json 的顶层结构。
type fileConfig struct {
	Providers map[string]providerConfig `json:"providers"`
}

// defaultConfig 返回 Provider 设置的系统默认值。
// 后续引入内置 Provider 时只需在这里补充。
func defaultConfig() fileConfig {
	return fileConfig{
		Providers: make(map[string]providerConfig),
	}
}

// Settings 是 Provider 设置的只读访问抽象。
type Settings interface {
	// List 按 ID 升序返回全部 Provider。
	List() []Provider
	// Get 按模型名称查找模型，返回该模型与其所属 Provider 的展平视图。
	// 模型名称在全部 Provider 范围内唯一。
	Get(name string) (ModelInfo, bool)
	// Reload 从底层存储重新加载配置。
	Reload() error
}

// Options 是加载 Provider 设置的参数。
type Options struct {
	// Paths 是 Provider 设置文件路径列表，优先级从低到高：
	// 索引越大优先级越高（0 < 1 < 2）。缺失的文件会被跳过。
	Paths []string
	// Loader 负责实际读取与解析，未指定时使用默认的 JSON Registry。
	Loader serialize.Loader
}

type settings struct {
	paths  []string
	loader serialize.Loader

	mu        sync.RWMutex
	providers map[string]Provider
	ids       []string
	models    map[string]ModelInfo
}

// Load 从 Options 指定的位置加载 Provider 设置。
//
// 所有文件都缺失时返回使用系统默认值的空设置，而不是错误。
func Load(opts Options) (Settings, error) {
	if len(opts.Paths) == 0 {
		return nil, errors.New("provider: no settings paths")
	}
	for i, p := range opts.Paths {
		if p == "" {
			return nil, fmt.Errorf("provider: empty settings path at index %d", i)
		}
	}
	loader := opts.Loader
	if loader == nil {
		loader = serialize.NewDefaultRegistry()
	}
	s := &settings{
		paths:  append([]string(nil), opts.Paths...),
		loader: loader,
	}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *settings) Reload() error {
	cfg := defaultConfig()
	if err := s.loader.LoadLayers(s.paths, &cfg); err != nil {
		return fmt.Errorf("provider: load settings: %w", err)
	}

	ids := make([]string, 0, len(cfg.Providers))
	for id := range cfg.Providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	next := make(map[string]Provider, len(cfg.Providers))
	models := make(map[string]ModelInfo)
	for _, id := range ids {
		p, err := newProvider(id, cfg.Providers[id])
		if err != nil {
			return err
		}
		next[id] = p
		for _, m := range p.Models() {
			if prev, dup := models[m.Name]; dup {
				return fmt.Errorf("provider: duplicate model name %q in providers %q and %q", m.Name, prev.Provider.ID(), id)
			}
			models[m.Name] = ModelInfo{Provider: p, Model: m}
		}
	}

	s.mu.Lock()
	s.providers = next
	s.ids = ids
	s.models = models
	s.mu.Unlock()
	return nil
}

func (s *settings) List() []Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Provider, 0, len(s.ids))
	for _, id := range s.ids {
		out = append(out, s.providers[id])
	}
	return out
}

func (s *settings) Get(name string) (ModelInfo, bool) {
	s.mu.RLock()
	mi, ok := s.models[name]
	s.mu.RUnlock()
	return mi, ok
}
