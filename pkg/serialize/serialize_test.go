package serialize

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sample struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

func TestJSONCodecRoundTrip(t *testing.T) {
	codec := JSONCodec{}
	if codec.Format() != FormatJSON {
		t.Fatalf("Format() = %q, want %q", codec.Format(), FormatJSON)
	}
	data, err := codec.Marshal(sample{Name: "a", Value: 1})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatalf("Marshal output should end with newline")
	}
	var got sample
	if err := codec.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got != (sample{Name: "a", Value: 1}) {
		t.Fatalf("round trip = %+v", got)
	}
}

func TestRegistryCodecLookup(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(JSONCodec{}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	c, err := r.Codec(FormatJSON)
	if err != nil || c.Format() != FormatJSON {
		t.Fatalf("Codec(JSON) = %v, %v", c, err)
	}
	c, err = r.CodecForPath("config/MODELS.JSON")
	if err != nil || c.Format() != FormatJSON {
		t.Fatalf("CodecForPath = %v, %v", c, err)
	}

	if _, err := r.Codec("yaml"); !errors.Is(err, ErrNoCodec) {
		t.Fatalf("Codec(yaml) err = %v, want ErrNoCodec", err)
	}
	if _, err := r.CodecForPath("config/models.yaml"); !errors.Is(err, ErrNoCodec) {
		t.Fatalf("CodecForPath(yaml) err = %v, want ErrNoCodec", err)
	}
	if _, err := r.CodecForPath("config/models"); !errors.Is(err, ErrNoCodec) {
		t.Fatalf("CodecForPath(no ext) err = %v, want ErrNoCodec", err)
	}
}

func TestRegistryRegisterConflicts(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(JSONCodec{}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Register(JSONCodec{}); err == nil {
		t.Fatal("expected duplicate format error")
	}

	// 零值 Registry 也可以直接注册。
	var zero Registry
	if err := zero.Register(JSONCodec{}); err != nil {
		t.Fatalf("zero Register: %v", err)
	}
	if err := zero.Register(nil); err == nil {
		t.Fatal("expected nil codec error")
	}
}

func TestRegistryLoadSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "settings.json")
	r := NewDefaultRegistry()

	want := sample{Name: "orca", Value: 42}
	if err := r.Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("perm = %o, want 644", info.Mode().Perm())
	}

	var got sample
	if err := r.Load(path, &got); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != want {
		t.Fatalf("loaded = %+v, want %+v", got, want)
	}
}

func TestRegistryLoadErrors(t *testing.T) {
	r := NewDefaultRegistry()
	if err := r.Load(filepath.Join(t.TempDir(), "missing.json"), &sample{}); err == nil {
		t.Fatal("expected error for missing file")
	}
	if err := r.Save(filepath.Join(t.TempDir(), "x.yaml"), sample{}); !errors.Is(err, ErrNoCodec) {
		t.Fatalf("Save unknown ext err = %v, want ErrNoCodec", err)
	}
}

func TestMerge(t *testing.T) {
	base := map[string]any{
		"a": "base",
		"nested": map[string]any{
			"keep":   true,
			"change": "old",
		},
		"list": []any{1, 2},
	}
	override := map[string]any{
		"a": "override",
		"nested": map[string]any{
			"change": "new",
			"add":    1,
		},
		"list": []any{3},
		"new":  "value",
	}

	got := Merge(base, override).(map[string]any)
	if got["a"] != "override" || got["new"] != "value" {
		t.Fatalf("top-level merge = %+v", got)
	}
	nested := got["nested"].(map[string]any)
	if nested["keep"] != true || nested["change"] != "new" || nested["add"] != 1 {
		t.Fatalf("nested merge = %+v", nested)
	}
	if len(got["list"].([]any)) != 1 {
		t.Fatalf("list should be replaced wholesale: %+v", got["list"])
	}

	// Merge 不应修改输入。
	if base["a"] != "base" {
		t.Fatal("Merge mutated base")
	}
	if base["nested"].(map[string]any)["change"] != "old" {
		t.Fatal("Merge mutated nested base")
	}

	if Merge(base, "scalar") != "scalar" {
		t.Fatal("scalar override should win")
	}
}

func TestRegistryLoadLayers(t *testing.T) {
	type provider struct {
		API     string   `json:"api"`
		BaseURL string   `json:"baseUrl"`
		Models  []string `json:"models"`
	}
	type config struct {
		Providers map[string]provider `json:"providers"`
	}

	dir := t.TempDir()
	home := filepath.Join(dir, "home.json")
	project := filepath.Join(dir, "project.json")
	missing := filepath.Join(dir, "missing.json")

	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write(home, `{"providers":{"p1":{"api":"v1","baseUrl":"http://home","models":["m1"]}}}`)
	write(project, `{"providers":{"p1":{"baseUrl":"http://project"},"p2":{"api":"v2"}}}`)

	r := NewDefaultRegistry()
	cfg := config{Providers: map[string]provider{
		"builtin": {API: "default"},
	}}
	if err := r.LoadLayers([]string{missing, home, project}, &cfg); err != nil {
		t.Fatalf("LoadLayers: %v", err)
	}
	p1 := cfg.Providers["p1"]
	if p1.API != "v1" {
		t.Errorf("p1.API = %q, want v1 from home", p1.API)
	}
	if p1.BaseURL != "http://project" {
		t.Errorf("p1.BaseURL = %q, want project override", p1.BaseURL)
	}
	if len(p1.Models) != 1 || p1.Models[0] != "m1" {
		t.Errorf("p1.Models = %v, want retained home models", p1.Models)
	}
	if _, ok := cfg.Providers["p2"]; !ok {
		t.Error("p2 from project missing")
	}
	if cfg.Providers["builtin"].API != "default" {
		t.Error("system default should be retained when not overridden")
	}

	// 索引越大优先级越高：反过来传参时以 home 为准。
	reversed := config{}
	if err := r.LoadLayers([]string{project, home}, &reversed); err != nil {
		t.Fatalf("LoadLayers reversed: %v", err)
	}
	if reversed.Providers["p1"].BaseURL != "http://home" {
		t.Errorf("reversed BaseURL = %q, want home", reversed.Providers["p1"].BaseURL)
	}

	// 所有文件缺失时保持默认值且不报错。
	def := config{Providers: map[string]provider{"builtin": {API: "default"}}}
	if err := r.LoadLayers([]string{missing}, &def); err != nil {
		t.Fatalf("LoadLayers all missing: %v", err)
	}
	if def.Providers["builtin"].API != "default" {
		t.Error("default lost when all files missing")
	}
}

func TestRegistryLoadLayersErrors(t *testing.T) {
	r := NewDefaultRegistry()
	dir := t.TempDir()

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := r.LoadLayers([]string{bad}, &sample{}); err == nil {
		t.Fatal("expected error for invalid json")
	}

	unknown := filepath.Join(dir, "x.yaml")
	if err := os.WriteFile(unknown, []byte("a: 1"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := r.LoadLayers([]string{unknown}, &sample{}); !errors.Is(err, ErrNoCodec) {
		t.Fatalf("unknown ext err = %v, want ErrNoCodec", err)
	}
}
