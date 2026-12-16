package llm

import (
	"errors"
	"testing"
)

func TestErrorFormat(t *testing.T) {
	tests := []struct {
		name string
		err  *Error
		want string
	}{
		{
			name: "empty",
			err:  &Error{},
			want: "llm: unknown error",
		},
		{
			name: "full",
			err: &Error{
				Provider:   "ollama",
				Model:      "ornith",
				StatusCode: 429,
				Code:       "rate_limit",
				Message:    "too many requests",
			},
			want: "llm: ollama ornith status 429 rate_limit: too many requests",
		},
		{
			name: "with cause",
			err: &Error{
				Provider: "deepseek",
				Message:  "request failed",
				Err:      errors.New("connection reset"),
			},
			want: "llm: deepseek: request failed: connection reset",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Fatalf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("boom")
	err := &Error{Message: "failed", Err: cause}
	if !errors.Is(err, cause) {
		t.Fatalf("errors.Is should match wrapped cause")
	}
}

// 编译期断言：所有流事件类型都实现了 StreamEvent。
var (
	_ StreamEvent = TextDelta{}
	_ StreamEvent = ReasoningDelta{}
	_ StreamEvent = ToolCallDelta{}
	_ StreamEvent = UsageEvent{}
	_ StreamEvent = DoneEvent{}
)
