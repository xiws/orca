package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xiws/orca/internal/settings/provider"
)

const sampleModels = `{
  "providers": {
    "deepseek": {
      "name": "deepseek-v4-flash",
      "api": "openai-completions",
      "baseUrl": "https://api.deepseek.com",
      "apiKey": "sk-test",
      "models": [
        {
          "id": "deepseek-flash",
          "name": "deepseek-flash",
          "contextWindow": 1048576,
          "supportsTools": true,
          "reasoning": false
        }
      ]
    }
  }
}`

func findProvider(s provider.Settings, id string) (provider.Provider, bool) {
	for _, p := range s.List() {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

func writeSettingsDir(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, provider.FileName), []byte(content), 0o644); err != nil {
		t.Fatalf("write models.json: %v", err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := writeSettingsDir(t, sampleModels)
	s, err := Load(Options{Paths: []string{dir}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	mi, ok := s.Providers().Get("deepseek-flash")
	if !ok {
		t.Fatal("deepseek-flash model not found")
	}
	p := mi.Provider
	if p.ID() != "deepseek" {
		t.Errorf("provider id = %q, want deepseek", p.ID())
	}
	if p.BaseURL() != "https://api.deepseek.com" || p.APIKey() != "sk-test" {
		t.Errorf("provider fields = %q / %q", p.BaseURL(), p.APIKey())
	}
	if mi.Model.ID != "deepseek-flash" || mi.Model.ContextWindow != 1048576 {
		t.Errorf("model = %+v", mi.Model)
	}
	if m, ok := p.Model("deepseek-flash"); !ok || m.ContextWindow != 1048576 {
		t.Errorf("model = %+v, %v", m, ok)
	}
}

func TestLoadMissingProvidersFileUsesDefaults(t *testing.T) {
	s, err := Load(Options{Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if list := s.Providers().List(); len(list) != 0 {
		t.Fatalf("List() len = %d, want 0", len(list))
	}
}

func TestLoadLayeredPaths(t *testing.T) {
	homeDir := writeSettingsDir(t, `{
		"providers": {
			"p1": {
				"api": "openai-completions",
				"baseUrl": "http://home",
				"apiKey": "home-key",
				"models": [{"id": "m1", "name": "home-model"}]
			},
			"home_only": {"api": "openai-completions"}
		}
	}`)
	projectDir := writeSettingsDir(t, `{
		"providers": {
			"p1": {"baseUrl": "http://project"},
			"project_only": {"api": "openai-completions"}
		}
	}`)

	// 索引 0 是 home（低优先级），索引 1 是项目（高优先级）。
	s, err := Load(Options{Paths: []string{homeDir, projectDir}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p1, ok := findProvider(s.Providers(), "p1")
	if !ok {
		t.Fatal("p1 not found")
	}
	if p1.BaseURL() != "http://project" {
		t.Errorf("p1.BaseURL() = %q, want project override", p1.BaseURL())
	}
	if p1.API() != "openai-completions" || p1.APIKey() != "home-key" {
		t.Errorf("p1 should retain home fields: API=%q APIKey=%q", p1.API(), p1.APIKey())
	}
	if len(p1.Models()) != 1 || p1.Models()[0].ID != "m1" {
		t.Errorf("p1.Models() = %+v, want home models retained", p1.Models())
	}
	if _, ok := findProvider(s.Providers(), "home_only"); !ok {
		t.Error("home_only missing")
	}
	if _, ok := findProvider(s.Providers(), "project_only"); !ok {
		t.Error("project_only missing")
	}
	if mi, ok := s.Providers().Get("home-model"); !ok || mi.Provider.ID() != "p1" || mi.Model.ID != "m1" {
		t.Errorf("Get(home-model) = %+v, %v", mi, ok)
	}

	// 项目未配置 p1 时使用 home；都未配置时使用默认值（空列表）。
	projectNoP1 := writeSettingsDir(t, `{"providers":{"project_only":{"api":"openai-completions"}}}`)
	fallback, err := Load(Options{Paths: []string{homeDir, projectNoP1}})
	if err != nil {
		t.Fatalf("Load fallback: %v", err)
	}
	if p, ok := findProvider(fallback.Providers(), "p1"); !ok || p.BaseURL() != "http://home" {
		t.Errorf("fallback p1 = %v, %v", p, ok)
	}

	// 两个目录都没有 models.json 时成功返回默认空设置。
	empty, err := Load(Options{Paths: []string{t.TempDir(), t.TempDir()}})
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if list := empty.Providers().List(); len(list) != 0 {
		t.Errorf("empty settings providers = %d, want 0", len(list))
	}
}

func TestLoadEmptyPathEntry(t *testing.T) {
	if _, err := Load(Options{Paths: []string{"", ".orca"}}); err == nil {
		t.Fatal("expected error for empty path entry")
	}
}
