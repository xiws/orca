package openai

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/xiws/orca/internal/llm"
)

// Stream 实现 llm.Stream，逐事件读取 chat/completions 的 SSE 响应。
type Stream struct {
	client *Client
	body   io.ReadCloser
	reader *bufio.Reader

	pending []llm.StreamEvent

	finishReason llm.FinishReason
	usage        *responseUsage
	usageEmitted bool
	sawFinish    bool
	doneEmitted  bool
	terminal     bool

	sentToolIDs   map[int]bool
	sentToolNames map[int]bool

	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// 编译期断言 Stream 实现了 llm.Stream。
var _ llm.Stream = (*Stream)(nil)

func newStream(client *Client, body io.ReadCloser) *Stream {
	return &Stream{
		client:        client,
		body:          body,
		reader:        bufio.NewReaderSize(body, 64<<10),
		sentToolIDs:   make(map[int]bool),
		sentToolNames: make(map[int]bool),
	}
}

// Next 返回下一个流事件，事件流正常结束时返回 io.EOF。
func (s *Stream) Next() (llm.StreamEvent, error) {
	for {
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		if s.terminal {
			return nil, io.EOF
		}
		if s.closed.Load() {
			return nil, s.client.apiError(0, "", "stream closed")
		}

		data, err := s.readEvent()
		if err != nil {
			if err == io.EOF {
				return s.handleEOF()
			}
			s.terminal = true
			return nil, s.client.wrap("read stream", err)
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			s.enqueueTerminal()
			s.terminal = true
			continue
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			s.terminal = true
			return nil, s.client.wrap("decode stream event", err)
		}
		if msg, code, ok := apiErrorFrom(chunk.Error); ok {
			s.terminal = true
			return nil, s.client.apiError(0, code, msg)
		}
		s.applyChunk(&chunk)
	}
}

// Close 关闭底层响应体，重复调用安全。
func (s *Stream) Close() error {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.closeErr = s.body.Close()
	})
	return s.closeErr
}

func (s *Stream) handleEOF() (llm.StreamEvent, error) {
	if s.doneEmitted || s.sawFinish || s.usage != nil {
		s.enqueueTerminal()
		s.terminal = true
		if len(s.pending) > 0 {
			ev := s.pending[0]
			s.pending = s.pending[1:]
			return ev, nil
		}
		return nil, io.EOF
	}
	s.terminal = true
	return nil, s.client.wrap("stream ended unexpectedly", io.ErrUnexpectedEOF)
}

func (s *Stream) enqueueTerminal() {
	if s.usage != nil && !s.usageEmitted {
		s.pending = append(s.pending, llm.UsageEvent{Usage: s.usage.toUsage()})
		s.usageEmitted = true
	}
	if !s.doneEmitted {
		s.pending = append(s.pending, llm.DoneEvent{FinishReason: s.finishReason})
		s.doneEmitted = true
	}
}

func (s *Stream) applyChunk(chunk *streamChunk) {
	if chunk.Usage != nil {
		s.usage = chunk.Usage
	}
	for _, choice := range chunk.Choices {
		delta := choice.Delta
		if reasoning := reasoningText(delta.ReasoningContent, delta.Reasoning); reasoning != "" {
			s.pending = append(s.pending, llm.ReasoningDelta{Text: reasoning})
		}
		if delta.Content != "" {
			s.pending = append(s.pending, llm.TextDelta{Text: string(delta.Content)})
		}
		for _, tc := range delta.ToolCalls {
			ev := llm.ToolCallDelta{
				Index:          tc.Index,
				ArgumentsDelta: tc.Function.Arguments,
			}
			if tc.ID != "" && !s.sentToolIDs[tc.Index] {
				ev.ID = tc.ID
				s.sentToolIDs[tc.Index] = true
			}
			if tc.Function.Name != "" && !s.sentToolNames[tc.Index] {
				ev.Name = tc.Function.Name
				s.sentToolNames[tc.Index] = true
			}
			s.pending = append(s.pending, ev)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			s.finishReason = mapFinishReason(*choice.FinishReason)
			s.sawFinish = true
		}
	}
}

// readEvent 按 SSE 规则读取一个事件的 data 内容。
// 多行 data: 以换行连接；忽略注释与其他字段。
func (s *Stream) readEvent() (string, error) {
	var data []string
	for {
		line, err := s.reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")

		if line == "" {
			if len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
			if err == io.EOF {
				return "", io.EOF
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			if err == io.EOF {
				if len(data) > 0 {
					return strings.Join(data, "\n"), nil
				}
				return "", io.EOF
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimPrefix(line, "data:")
			value = strings.TrimPrefix(value, " ")
			data = append(data, value)
		}
		if err == io.EOF {
			if len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
			return "", io.EOF
		}
	}
}
