// Package provider 定义 Provider 设置的抽象。
//
// 外部只需要依赖 Provider 与 Settings 接口，不关心配置文件的格式与位置。
package provider

import (
	"fmt"
	"os"
)

// FileName 是 Provider 设置在设置目录下的文件名。
const FileName = "models.json"

// Model 描述单个模型的配置。
// Name 是用户可自行编辑的模型名称，在同一份设置的全部 Provider 范围内必须唯一，
// 也是 Settings.Get 查找模型时使用的标识。
type Model struct {
	ID                        string   `json:"id"`
	Name                      string   `json:"name"`
	ContextWindow             int      `json:"contextWindow,omitempty"`
	MaxOutputTokens           int      `json:"maxOutputTokens,omitempty"`
	SupportsTools             bool     `json:"supportsTools,omitempty"`
	SupportsStreaming         bool     `json:"supportsStreaming,omitempty"`
	SupportsParallelToolCalls bool     `json:"supportsParallelToolCalls,omitempty"`
	Reasoning                 bool     `json:"reasoning,omitempty"`
	DefaultTemperature        *float64 `json:"defaultTemperature,omitempty"`
}

// Provider 是模型提供者配置的只读抽象。
type Provider interface {
	// ID 是 Provider 的配置键，例如 "ollama"。
	ID() string
	// Name 是展示名称；未配置时回退为 ID。
	Name() string
	// API 是协议/接口类型，例如 "openai-completions"。
	API() string
	// BaseURL 是接口根地址。
	BaseURL() string
	// APIKey 返回配置中直接写入的密钥（可能为空）。
	APIKey() string
	// APIKeyEnv 返回读取密钥的环境变量名（可能为空）。
	APIKeyEnv() string
	// ResolveAPIKey 优先返回 APIKey，为空时读取 APIKeyEnv 指向的环境变量。
	ResolveAPIKey() string
	// TimeoutMs 是请求超时毫秒数，0 表示未配置。
	TimeoutMs() int
	// MaxConcurrency 是最大并发数，0 表示未配置。
	MaxConcurrency() int
	// Models 返回配置的模型列表副本。
	Models() []Model
	// Model 按 ID 查找模型。
	Model(id string) (Model, bool)
}

// ModelInfo 是 Provider 与其中指定模型的展平视图。
// 一个 Provider 可以配置多个模型；ModelInfo 把模型从 Provider 中取出，
// 同时保留其所属的 Provider，便于直接访问两者的配置。
type ModelInfo struct {
	// Provider 是该模型所属的 Provider。
	Provider Provider
	// Model 是选定的模型。
	Model Model
}

type providerConfig struct {
	Name           string  `json:"name"`
	API            string  `json:"api"`
	BaseURL        string  `json:"baseUrl"`
	APIKey         string  `json:"apiKey"`
	APIKeyEnv      string  `json:"apiKeyEnv"`
	TimeoutMs      int     `json:"timeoutMs"`
	MaxConcurrency int     `json:"maxConcurrency"`
	Models         []Model `json:"models"`
}

type provider struct {
	id  string
	cfg providerConfig
}

func newProvider(id string, cfg providerConfig) (*provider, error) {
	if id == "" {
		return nil, fmt.Errorf("provider: empty provider id")
	}
	seenIDs := make(map[string]struct{}, len(cfg.Models))
	seenNames := make(map[string]struct{}, len(cfg.Models))
	for i, m := range cfg.Models {
		if m.ID == "" {
			return nil, fmt.Errorf("provider %q: model at index %d has empty id", id, i)
		}
		if _, dup := seenIDs[m.ID]; dup {
			return nil, fmt.Errorf("provider %q: duplicate model id %q", id, m.ID)
		}
		seenIDs[m.ID] = struct{}{}
		if m.Name == "" {
			return nil, fmt.Errorf("provider %q: model at index %d has empty name", id, i)
		}
		if _, dup := seenNames[m.Name]; dup {
			return nil, fmt.Errorf("provider %q: duplicate model name %q", id, m.Name)
		}
		seenNames[m.Name] = struct{}{}
	}
	return &provider{id: id, cfg: cfg}, nil
}

func (p *provider) ID() string { return p.id }

func (p *provider) Name() string {
	if p.cfg.Name != "" {
		return p.cfg.Name
	}
	return p.id
}

func (p *provider) API() string { return p.cfg.API }

func (p *provider) BaseURL() string { return p.cfg.BaseURL }

func (p *provider) APIKey() string { return p.cfg.APIKey }

func (p *provider) APIKeyEnv() string { return p.cfg.APIKeyEnv }

func (p *provider) ResolveAPIKey() string {
	if p.cfg.APIKey != "" {
		return p.cfg.APIKey
	}
	if p.cfg.APIKeyEnv != "" {
		return os.Getenv(p.cfg.APIKeyEnv)
	}
	return ""
}

func (p *provider) TimeoutMs() int { return p.cfg.TimeoutMs }

func (p *provider) MaxConcurrency() int { return p.cfg.MaxConcurrency }

func (p *provider) Models() []Model {
	out := make([]Model, len(p.cfg.Models))
	copy(out, p.cfg.Models)
	return out
}

func (p *provider) Model(id string) (Model, bool) {
	for _, m := range p.cfg.Models {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}
