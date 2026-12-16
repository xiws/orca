package provider

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xiws/orca/pkg/serialize"
)

const sampleConfig = `{
  "providers": {
    "ollama": {
      "name": "Ollama (Local)",
      "api": "openai-completions",
      "baseUrl": "http://localhost:11434/v1",
      "apiKey": "ollama",
      "timeoutMs": 120000,
      "maxConcurrency": 1,
      "models": [
        {
          "id": "ornith:latest",
          "name": "ornith",
          "contextWindow": 65536,
          "maxOutputTokens": 4096,
          "supportsTools": true,
          "supportsStreaming": true,
          "supportsParallelToolCalls": true,
          "reasoning": false,
          "defaultTemperature": 0.2
        },
        {
          "id": "ornith-1.5:9b",
          "name": "ornith-1.5:9b",
          "contextWindow": 65536,
          "maxOutputTokens": 4096,
          "supportsTools": true
        }
      ]
    },
    "qwen_deepseek": {
      "name": "deepseek-v4-flash",
      "api": "openai-completions",
      "baseUrl": "https://dashscope.aliyuncs.com/compatible-mode/v1",
      "apiKeyEnv": "DASHSCOPE_API_KEY",
      "models": [
        {
          "id": "deepseek-v4-flash",
          "name": "deepseek-v4-flash",
          "contextWindow": 1048576,
          "maxOutputTokens": 8192,
          "supportsTools": true
        }
      ]
    }
  }
}`

func findProvider(s Settings, id string) (Provider, bool) {
	for _, p := range s.List() {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadProviders(t *testing.T) {
	path := writeFile(t, t.TempDir(), FileName, sampleConfig)
	s, err := Load(Options{Paths: []string{path}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	list := s.List()
	if len(list) != 2 {
		t.Fatalf("len(List()) = %d, want 2", len(list))
	}
	if list[0].ID() != "ollama" || list[1].ID() != "qwen_deepseek" {
		t.Fatalf("List order = [%s, %s], want sorted by id", list[0].ID(), list[1].ID())
	}

	p, ok := findProvider(s, "ollama")
	if !ok {
		t.Fatal("provider ollama not found")
	}
	if p.Name() != "Ollama (Local)" {
		t.Errorf("Name = %q", p.Name())
	}
	if p.API() != "openai-completions" {
		t.Errorf("API = %q", p.API())
	}
	if p.BaseURL() != "http://localhost:11434/v1" {
		t.Errorf("BaseURL = %q", p.BaseURL())
	}
	if p.APIKey() != "ollama" || p.ResolveAPIKey() != "ollama" {
		t.Errorf("APIKey/ResolveAPIKey = %q/%q", p.APIKey(), p.ResolveAPIKey())
	}
	if p.TimeoutMs() != 120000 || p.MaxConcurrency() != 1 {
		t.Errorf("TimeoutMs/MaxConcurrency = %d/%d", p.TimeoutMs(), p.MaxConcurrency())
	}
	models := p.Models()
	if len(models) != 2 {
		t.Fatalf("len(Models()) = %d, want 2", len(models))
	}
	// 返回的切片副本不应影响内部状态。
	models[0].ID = "mutated"
	if m, _ := p.Model("ornith:latest"); m.ID != "ornith:latest" {
		t.Errorf("Models() returned internal slice")
	}

	m, ok := p.Model("ornith:latest")
	if !ok {
		t.Fatal("Model(ornith:latest) not found")
	}
	if m.ContextWindow != 65536 || m.MaxOutputTokens != 4096 || !m.SupportsTools || !m.SupportsStreaming || !m.SupportsParallelToolCalls {
		t.Errorf("model fields = %+v", m)
	}
	if m.DefaultTemperature == nil || *m.DefaultTemperature != 0.2 {
		t.Errorf("DefaultTemperature = %v", m.DefaultTemperature)
	}
	if _, ok := p.Model("missing"); ok {
		t.Error("Model(missing) unexpectedly found")
	}

	mi, ok := s.Get("ornith")
	if !ok {
		t.Fatal("Get(ornith) not found")
	}
	if mi.Provider.ID() != "ollama" {
		t.Errorf("Get(ornith).Provider.ID() = %q, want ollama", mi.Provider.ID())
	}
	if mi.Model.ID != "ornith:latest" || mi.Model.Name != "ornith" {
		t.Errorf("Get(ornith).Model = %+v", mi.Model)
	}
	if mi.Model.ContextWindow != 65536 || !mi.Model.SupportsTools {
		t.Errorf("Get(ornith).Model fields = %+v", mi.Model)
	}

	mi, ok = s.Get("deepseek-v4-flash")
	if !ok {
		t.Fatal("Get(deepseek-v4-flash) not found")
	}
	if mi.Provider.ID() != "qwen_deepseek" || mi.Model.ID != "deepseek-v4-flash" {
		t.Errorf("Get(deepseek-v4-flash) = %+v", mi)
	}

	if _, ok := s.Get("missing"); ok {
		t.Error("Get(missing) unexpectedly found")
	}

	q, ok := findProvider(s, "qwen_deepseek")
	if !ok {
		t.Fatal("provider qwen_deepseek not found")
	}
	t.Setenv("DASHSCOPE_API_KEY", "env-secret")
	if q.ResolveAPIKey() != "env-secret" {
		t.Errorf("ResolveAPIKey from env = %q", q.ResolveAPIKey())
	}
}

func TestNameFallsBackToID(t *testing.T) {
	path := writeFile(t, t.TempDir(), FileName, `{"providers":{"p1":{"api":"openai-completions"}}}`)
	s, err := Load(Options{Paths: []string{path}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, _ := findProvider(s, "p1")
	if p.Name() != "p1" {
		t.Errorf("Name = %q, want p1", p.Name())
	}
}

func TestLoadMissingFilesUsesDefaults(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(Options{Paths: []string{
		filepath.Join(dir, "home.json"),
		filepath.Join(dir, "project.json"),
	}})
	if err != nil {
		t.Fatalf("Load with missing files should use defaults: %v", err)
	}
	if got := len(s.List()); got != 0 {
		t.Fatalf("List() len = %d, want 0", got)
	}
}

func TestLoadLayeredPrecedence(t *testing.T) {
	dir := t.TempDir()
	// home 层（低优先级）：完整定义 p1。
	home := writeFile(t, dir, "home.json", `{
		"providers": {
			"p1": {
				"name": "Home P1",
				"api": "openai-completions",
				"baseUrl": "http://home",
				"apiKey": "home-key",
				"models": [{"id": "home-model", "name": "home-model", "contextWindow": 1024}]
			},
			"home_only": {"api": "openai-completions"}
		}
	}`)
	// 项目层（高优先级）：覆盖 p1 的 baseUrl，并新增 project_only。
	project := writeFile(t, dir, "project.json", `{
		"providers": {
			"p1": {
				"baseUrl": "http://project"
			},
			"project_only": {"api": "openai-completions", "models": [{"id": "proj-model", "name": "proj-model"}]}
		}
	}`)

	s, err := Load(Options{Paths: []string{home, project}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	p1, ok := findProvider(s, "p1")
	if !ok {
		t.Fatal("p1 not found")
	}
	if p1.Name() != "Home P1" {
		t.Errorf("p1.Name() = %q, want Home P1 from home", p1.Name())
	}
	if p1.BaseURL() != "http://project" {
		t.Errorf("p1.BaseURL() = %q, want project override", p1.BaseURL())
	}
	if p1.APIKey() != "home-key" {
		t.Errorf("p1.APIKey() = %q, want home key", p1.APIKey())
	}
	if len(p1.Models()) != 1 || p1.Models()[0].ID != "home-model" {
		t.Errorf("p1.Models() = %+v, want home models retained", p1.Models())
	}
	if _, ok := findProvider(s, "home_only"); !ok {
		t.Error("home_only provider missing")
	}
	if _, ok := findProvider(s, "project_only"); !ok {
		t.Error("project_only provider missing")
	}
	if mi, ok := s.Get("home-model"); !ok || mi.Provider.ID() != "p1" || mi.Model.ContextWindow != 1024 {
		t.Errorf("Get(home-model) = %+v, %v", mi, ok)
	}
	if mi, ok := s.Get("proj-model"); !ok || mi.Provider.ID() != "project_only" {
		t.Errorf("Get(proj-model) = %+v, %v", mi, ok)
	}

	// 只有 home 设置时使用 home；只有项目设置时使用项目。
	homeOnly := writeFile(t, dir, "home_only.json", `{"providers":{"p1":{"baseUrl":"http://home"}}}`)
	onlyHome, err := Load(Options{Paths: []string{homeOnly, filepath.Join(dir, "missing.json")}})
	if err != nil {
		t.Fatalf("Load home only: %v", err)
	}
	if p, ok := findProvider(onlyHome, "p1"); !ok || p.BaseURL() != "http://home" {
		t.Errorf("home-only fallback = %v, %v", p, ok)
	}

	onlyProject, err := Load(Options{Paths: []string{filepath.Join(dir, "missing.json"), project}})
	if err != nil {
		t.Fatalf("Load project only: %v", err)
	}
	if p, ok := findProvider(onlyProject, "p1"); !ok || p.BaseURL() != "http://project" {
		t.Errorf("project-only fallback = %v, %v", p, ok)
	}
}

func TestLoadValidation(t *testing.T) {
	cases := map[string]Options{
		"no paths":                              {},
		"empty path":                            {Paths: []string{""}},
		"empty id":                              {},
		"empty model id":                        {},
		"empty model name":                      {},
		"duplicate model id":                    {},
		"duplicate model name in provider":      {},
		"duplicate model name across providers": {},
	}
	contents := map[string]string{
		"empty id":                              `{"providers":{"":{"api":"x"}}}`,
		"empty model id":                        `{"providers":{"p":{"models":[{"name":"n"}]}}}`,
		"empty model name":                      `{"providers":{"p":{"models":[{"id":"m"}]}}}`,
		"duplicate model id":                    `{"providers":{"p":{"models":[{"id":"m","name":"a"},{"id":"m","name":"b"}]}}}`,
		"duplicate model name in provider":      `{"providers":{"p":{"models":[{"id":"m1","name":"same"},{"id":"m2","name":"same"}]}}}`,
		"duplicate model name across providers": `{"providers":{"p1":{"models":[{"id":"m1","name":"same"}]},"p2":{"models":[{"id":"m2","name":"same"}]}}}`,
	}
	for name := range cases {
		t.Run(name, func(t *testing.T) {
			opts := cases[name]
			if name != "no paths" && name != "empty path" {
				opts.Paths = []string{writeFile(t, t.TempDir(), FileName, contents[name])}
			}
			if _, err := Load(opts); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestReload(t *testing.T) {
	path := writeFile(t, t.TempDir(), FileName, `{"providers":{"p1":{"api":"v1"}}}`)
	s, err := Load(Options{Paths: []string{path}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"providers":{"p2":{"api":"v2"}}}`), 0o644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if err := s.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if _, ok := findProvider(s, "p1"); ok {
		t.Error("p1 should be gone after reload")
	}
	p, ok := findProvider(s, "p2")
	if !ok || p.API() != "v2" {
		t.Fatalf("p2 after reload = %v, %v", p, ok)
	}
}

func TestReloadKeepsPreviousStateOnError(t *testing.T) {
	path := writeFile(t, t.TempDir(), FileName, `{"providers":{"p1":{"api":"v1"}}}`)
	s, err := Load(Options{Paths: []string{path}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := os.WriteFile(path, []byte(`not json`), 0o644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if err := s.Reload(); err == nil {
		t.Fatal("expected reload error")
	}
	if _, ok := findProvider(s, "p1"); !ok {
		t.Fatal("previous state should survive failed reload")
	}
}

// memoryLoader 证明 provider 只依赖 serialize.Loader 抽象。
type memoryLoader struct {
	path string
	body string
}

func (l *memoryLoader) Load(path string, v any) error {
	if path != l.path {
		return os.ErrNotExist
	}
	return json.Unmarshal([]byte(l.body), v)
}

func (l *memoryLoader) LoadLayers(paths []string, v any) error {
	var merged any
	found := false
	for _, path := range paths {
		if path != l.path {
			continue
		}
		var doc any
		if err := json.Unmarshal([]byte(l.body), &doc); err != nil {
			return err
		}
		if !found {
			merged = doc
			found = true
		} else {
			merged = serialize.Merge(merged, doc)
		}
	}
	if !found || v == nil {
		return nil
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (l *memoryLoader) Save(string, any) error {
	return errors.New("not implemented")
}

func TestLoadUsesLoaderAbstraction(t *testing.T) {
	loader := &memoryLoader{
		path: "virtual/models.json",
		body: `{"providers":{"p1":{"name":"Virtual","api":"openai-completions","models":[{"id":"v1","name":"virtual-model"}]}}}`,
	}
	s, err := Load(Options{Paths: []string{"virtual/models.json"}, Loader: loader})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, ok := findProvider(s, "p1")
	if !ok || p.Name() != "Virtual" {
		t.Fatalf("p1 = %v, %v", p, ok)
	}
	if mi, ok := s.Get("virtual-model"); !ok || mi.Provider.Name() != "Virtual" || mi.Model.ID != "v1" {
		t.Fatalf("Get(virtual-model) = %+v, %v", mi, ok)
	}
}
