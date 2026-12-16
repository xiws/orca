package main

import "encoding/json"

// 与 AG-UI / CopilotKit RunAgentInput 对齐的最小子集。
type RunAgentInput struct {
	ThreadID       string         `json:"threadId"`
	RunID          string         `json:"runId"`
	State          map[string]any `json:"state,omitempty"`
	Messages       []Message      `json:"messages"`
	Tools          []Tool         `json:"tools,omitempty"`
	Context        []ContextItem  `json:"context,omitempty"`
	ForwardedProps map[string]any `json:"forwardedProps,omitempty"`
}

type Message struct {
	ID         string     `json:"id"`
	Role       string     `json:"role"`
	Content    any        `json:"content,omitempty"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	ToolCalls  []ToolCall `json:"toolCalls,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type,omitempty"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

type ContextItem struct {
	Description string `json:"description"`
	Value       string `json:"value"`
}

// text 提取消息文本，兼容 AG-UI 的字符串与内容分片数组两种 content 形态。
func (m Message) text() string {
	switch content := m.Content.(type) {
	case string:
		return content
	case []any:
		out := ""
		for _, part := range content {
			item, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := item["text"].(string); ok {
				out += text
			}
		}
		return out
	default:
		return ""
	}
}

// runtimeInfo 对应 GET {basePath}/info 的响应。
// 结构参照 @copilotkit/runtime 1.93.0 的真实输出，前端据此发现 agent 与传输模式。
type runtimeInfo struct {
	Version                       string               `json:"version"`
	Agents                        map[string]agentInfo `json:"agents"`
	AudioFileTranscriptionEnabled bool                 `json:"audioFileTranscriptionEnabled"`
	Mode                          string               `json:"mode"`
	ThreadEndpoints               threadEndpointsInfo  `json:"threadEndpoints"`
	Suggestions                   bool                 `json:"suggestions"`
	A2UIEnabled                   bool                 `json:"a2uiEnabled"`
	OpenGenerativeUIEnabled       bool                 `json:"openGenerativeUIEnabled"`
	TelemetryDisabled             bool                 `json:"telemetryDisabled"`
}

type agentInfo struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	ClassName    string         `json:"className"`
	Capabilities map[string]any `json:"capabilities"`
}

type threadEndpointsInfo struct {
	List             bool `json:"list"`
	Inspect          bool `json:"inspect"`
	Mutations        bool `json:"mutations"`
	RealtimeMetadata bool `json:"realtimeMetadata"`
}

func buildRuntimeInfo(agentName string) runtimeInfo {
	return runtimeInfo{
		Version: "1.93.0-go-demo",
		Agents: map[string]agentInfo{
			"default": {
				Name:        agentName,
				Description: "Go 版 CopilotKit Runtime 示例 agent（本地规则回复）",
				ClassName:   "GoDemoAgent",
				Capabilities: map[string]any{
					"tools":          map[string]any{"supported": true, "clientProvided": true},
					"transport":      map[string]any{"streaming": true},
					"humanInTheLoop": map[string]any{"interrupts": false},
					"identity":       map[string]any{"type": "built-in"},
				},
			},
		},
		AudioFileTranscriptionEnabled: false,
		Mode:                          "sse",
		ThreadEndpoints: threadEndpointsInfo{
			List:             false,
			Inspect:          false,
			Mutations:        false,
			RealtimeMetadata: false,
		},
		Suggestions:             true,
		A2UIEnabled:             false,
		OpenGenerativeUIEnabled: false,
		TelemetryDisabled:       true,
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
