// Package serialize 提供与具体格式无关的序列化抽象。
//
// Codec 描述一种序列化格式的能力，Registry 按格式或文件扩展名选择 Codec，
// 并基于 Codec 提供文件级 Load/Save。上层模块（如 settings）只依赖
// Codec / Loader 抽象，不关心底层使用的是 JSON 还是其他格式。
package serialize

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Format 是序列化格式的标识。
type Format string

// FormatJSON 是 JSON 格式标识。
const FormatJSON Format = "json"

// ErrNoCodec 表示没有为指定格式或扩展名注册 Codec。
var ErrNoCodec = errors.New("serialize: no codec registered")

// Codec 是通用序列化编解码抽象。
type Codec interface {
	Format() Format
	// Extensions 返回该格式对应的文件扩展名，例如 ".json"。
	Extensions() []string
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}

// Loader 是配置读写的通用抽象，屏蔽具体序列化格式与文件细节。
type Loader interface {
	Load(path string, v any) error
	// LoadLayers 按优先级从低到高加载多个 path 并合并到 v。
	// paths 索引越大优先级越高（0 < 1 < 2），缺失的文件会被跳过，
	// v 中已有但文件中未出现的值保持不变（即系统默认值）。
	LoadLayers(paths []string, v any) error
	Save(path string, v any) error
}

// Registry 管理 Codec，并实现 Loader。
//
// Registry 的零值可以直接使用；并发读写是安全的。
type Registry struct {
	mu       sync.RWMutex
	byFormat map[Format]Codec
	byExt    map[string]Codec
}

// NewRegistry 创建一个注册了给定 Codec 的 Registry。
func NewRegistry(codecs ...Codec) *Registry {
	r := &Registry{}
	for _, c := range codecs {
		if c != nil {
			if err := r.Register(c); err != nil {
				panic(err)
			}
		}
	}
	return r
}

// NewDefaultRegistry 返回注册了内置 JSON Codec 的 Registry。
func NewDefaultRegistry() *Registry {
	return NewRegistry(JSONCodec{})
}

func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" || ext == "." {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// Register 注册一个 Codec。相同格式或相同扩展名重复注册会返回错误。
func (r *Registry) Register(c Codec) error {
	if c == nil {
		return errors.New("serialize: nil codec")
	}
	format := c.Format()
	if format == "" {
		return errors.New("serialize: codec with empty format")
	}
	exts := c.Extensions()
	if len(exts) == 0 {
		return fmt.Errorf("serialize: codec %q has no extensions", format)
	}

	normalized := make([]string, 0, len(exts))
	seen := make(map[string]struct{}, len(exts))
	for _, ext := range exts {
		ext = normalizeExt(ext)
		if ext == "" {
			return fmt.Errorf("serialize: codec %q has invalid extension", format)
		}
		if _, dup := seen[ext]; dup {
			continue
		}
		seen[ext] = struct{}{}
		normalized = append(normalized, ext)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byFormat == nil {
		r.byFormat = make(map[Format]Codec)
	}
	if r.byExt == nil {
		r.byExt = make(map[string]Codec)
	}
	if _, ok := r.byFormat[format]; ok {
		return fmt.Errorf("serialize: format %q already registered", format)
	}
	for _, ext := range normalized {
		if prev, ok := r.byExt[ext]; ok {
			return fmt.Errorf("serialize: extension %q already registered by %q", ext, prev.Format())
		}
	}
	r.byFormat[format] = c
	for _, ext := range normalized {
		r.byExt[ext] = c
	}
	return nil
}

// Codec 按格式查找 Codec。
func (r *Registry) Codec(format Format) (Codec, error) {
	if format == "" {
		return nil, fmt.Errorf("%w: empty format", ErrNoCodec)
	}
	r.mu.RLock()
	c, ok := r.byFormat[format]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: format %q", ErrNoCodec, format)
	}
	return c, nil
}

// CodecForPath 按文件的扩展名查找 Codec。
func (r *Registry) CodecForPath(path string) (Codec, error) {
	ext := normalizeExt(filepath.Ext(path))
	if ext == "" {
		return nil, fmt.Errorf("%w: path %q has no extension", ErrNoCodec, path)
	}
	r.mu.RLock()
	c, ok := r.byExt[ext]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: extension %q", ErrNoCodec, ext)
	}
	return c, nil
}

// Marshal 使用指定格式序列化 v。
func (r *Registry) Marshal(format Format, v any) ([]byte, error) {
	c, err := r.Codec(format)
	if err != nil {
		return nil, err
	}
	data, err := c.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("serialize: marshal %s: %w", format, err)
	}
	return data, nil
}

// Unmarshal 使用指定格式反序列化 data 到 v。
func (r *Registry) Unmarshal(format Format, data []byte, v any) error {
	c, err := r.Codec(format)
	if err != nil {
		return err
	}
	if err := c.Unmarshal(data, v); err != nil {
		return fmt.Errorf("serialize: unmarshal %s: %w", format, err)
	}
	return nil
}

// Load 读取 path 并按扩展名选择 Codec 反序列化到 v。
func (r *Registry) Load(path string, v any) error {
	c, err := r.CodecForPath(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("serialize: read %s: %w", path, err)
	}
	if err := c.Unmarshal(data, v); err != nil {
		return fmt.Errorf("serialize: unmarshal %s: %w", path, err)
	}
	return nil
}

// LoadLayers 按优先级从低到高加载 paths 中的配置文件并合并到 v。
//
// paths 的索引越大优先级越高（0 < 1 < 2）；不存在的文件会被跳过；
// 所有文件都未设置的值会保留 v 中已有的内容（系统默认值）。
func (r *Registry) LoadLayers(paths []string, v any) error {
	var (
		merged     any
		firstCodec Codec
		firstData  []byte
		firstPath  string
		found      int
	)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("serialize: read %s: %w", path, err)
		}
		c, err := r.CodecForPath(path)
		if err != nil {
			return err
		}
		var doc any
		if err := c.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("serialize: unmarshal %s: %w", path, err)
		}
		if found == 0 {
			merged = doc
			firstCodec = c
			firstData = data
			firstPath = path
		} else {
			merged = Merge(merged, doc)
		}
		found++
	}
	if found == 0 || v == nil {
		return nil
	}
	if found == 1 {
		if err := firstCodec.Unmarshal(firstData, v); err != nil {
			return fmt.Errorf("serialize: unmarshal %s: %w", firstPath, err)
		}
		return nil
	}
	data, err := firstCodec.Marshal(merged)
	if err != nil {
		return fmt.Errorf("serialize: marshal merged configuration: %w", err)
	}
	if err := firstCodec.Unmarshal(data, v); err != nil {
		return fmt.Errorf("serialize: unmarshal merged configuration: %w", err)
	}
	return nil
}

// Save 按 path 的扩展名选择 Codec 序列化 v 并写入文件。
//
// 写入会创建缺失的父目录，并通过同目录临时文件加改名的方式原子落盘。
func (r *Registry) Save(path string, v any) error {
	c, err := r.CodecForPath(path)
	if err != nil {
		return err
	}
	data, err := c.Marshal(v)
	if err != nil {
		return fmt.Errorf("serialize: marshal %s: %w", path, err)
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("serialize: mkdir %s: %w", dir, err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".serialize-*")
	if err != nil {
		return fmt.Errorf("serialize: create temp for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("serialize: write %s: %w", path, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("serialize: chmod %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("serialize: close temp for %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("serialize: replace %s: %w", path, err)
	}
	return nil
}
