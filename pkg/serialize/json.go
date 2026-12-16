package serialize

import (
	"encoding/json"
	"fmt"
)

// JSONCodec 使用 encoding/json 实现 Codec。
type JSONCodec struct{}

// Format 返回 FormatJSON。
func (JSONCodec) Format() Format { return FormatJSON }

// Extensions 返回 JSON 文件扩展名。
func (JSONCodec) Extensions() []string { return []string{".json"} }

// Marshal 将 v 编码为带缩进的 JSON。
func (JSONCodec) Marshal(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Unmarshal 将 JSON 数据解码到 v。
func (JSONCodec) Unmarshal(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("json: %w", err)
	}
	return nil
}
