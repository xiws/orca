package llm

// Stream 是大模型增量输出的抽象。
// 调用方反复调用 Next 读取事件直到返回 io.EOF，使用完毕后必须调用 Close。
type Stream interface {
	// Next 返回下一个事件。事件流正常结束时返回 io.EOF，
	// 其他错误表示流异常中断。
	Next() (StreamEvent, error)
	// Close 释放流占用的资源，实现应保证重复调用安全。
	Close() error
}

// StreamEvent 是流中的单个事件。
// 当前的事件类型为 TextDelta、ReasoningDelta、ToolCallDelta、
// UsageEvent 与 DoneEvent。
type StreamEvent interface {
	streamEvent()
}

// TextDelta 是 assistant 文本内容的增量。
type TextDelta struct {
	Text string
}

func (TextDelta) streamEvent() {}

// ReasoningDelta 是 assistant 思考内容的增量。
type ReasoningDelta struct {
	Text string
}

func (ReasoningDelta) streamEvent() {}

// ToolCallDelta 是工具调用的增量片段。
// 同一个工具调用可能由多个片段拼装而成：调用方按 Index 归并，
// 首个片段携带 ID 与 Name，后续片段只追加 ArgumentsDelta。
type ToolCallDelta struct {
	// Index 是该工具调用在本次回复中的序号。
	Index int
	// ID 是调用唯一标识，仅首个片段非空。
	ID string
	// Name 是工具名，仅首个片段非空。
	Name string
	// ArgumentsDelta 是参数 JSON 的增量文本。
	ArgumentsDelta string
}

func (ToolCallDelta) streamEvent() {}

// UsageEvent 报告 token 用量。
type UsageEvent struct {
	Usage Usage
}

func (UsageEvent) streamEvent() {}

// DoneEvent 表示模型生成结束，事件流随后以 io.EOF 结束。
type DoneEvent struct {
	FinishReason FinishReason
}

func (DoneEvent) streamEvent() {}
