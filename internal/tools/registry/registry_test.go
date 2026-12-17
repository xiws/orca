package registry_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/xiws/orca/internal/llm"
	"github.com/xiws/orca/internal/tools"
	"github.com/xiws/orca/internal/tools/registry"
)

type fakeTool struct {
	def     llm.Tool
	execute func(ctx context.Context, call tools.Call) (tools.Result, error)
}

func (f *fakeTool) Definition() llm.Tool { return f.def }

func (f *fakeTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	if f.execute == nil {
		return tools.Result{Content: f.def.Name + ":" + string(call.Arguments)}, nil
	}
	return f.execute(ctx, call)
}

func newFake(name string) *fakeTool {
	return &fakeTool{def: llm.Tool{
		Name:        name,
		Description: "fake " + name,
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}}
}

func TestRegisterGetListDefinitions(t *testing.T) {
	r, err := registry.New(newFake("beta"), newFake("alpha"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	got, ok := r.Get("alpha")
	if !ok || got.Definition().Name != "alpha" {
		t.Fatalf("Get(alpha) = %v, %v", got, ok)
	}
	if _, ok := r.Get("missing"); ok {
		t.Fatal("Get(missing) should return false")
	}

	list := r.List()
	if len(list) != 2 || list[0].Definition().Name != "beta" || list[1].Definition().Name != "alpha" {
		t.Fatalf("List order = %v", list)
	}
	defs := r.Definitions()
	if len(defs) != 2 || defs[0].Name != "beta" || defs[1].Name != "alpha" {
		t.Fatalf("Definitions order = %v", defs)
	}
	if string(defs[0].Parameters) != `{"type":"object"}` {
		t.Fatalf("Parameters = %s", defs[0].Parameters)
	}

	// List 返回快照，修改不影响 Registry 内部状态。
	list[0] = newFake("other")
	if first := r.List()[0].Definition().Name; first != "beta" {
		t.Fatalf("List is not a snapshot: %q", first)
	}
}

func TestRegisterErrors(t *testing.T) {
	r := &registry.Registry{} // 零值可用
	if err := r.Register(nil); err == nil {
		t.Fatal("expected error for nil tool")
	} else {
		var toolErr *tools.Error
		if !errors.As(err, &toolErr) || toolErr.Code != "invalid_tool" {
			t.Fatalf("nil tool error = %v", err)
		}
	}

	if err := r.Register(newFake("")); err == nil {
		t.Fatal("expected error for empty name")
	}

	if err := r.Register(newFake("read")); err != nil {
		t.Fatalf("Register: %v", err)
	}
	err := r.Register(newFake("read"))
	if err == nil {
		t.Fatal("expected duplicate error")
	}
	var toolErr *tools.Error
	if !errors.As(err, &toolErr) || toolErr.Code != "duplicate" || toolErr.Tool != "read" {
		t.Fatalf("duplicate error = %v", err)
	}
}

func TestNewReturnsErrorOnInvalidTool(t *testing.T) {
	if _, err := registry.New(newFake("ok"), newFake("")); err == nil {
		t.Fatal("expected error from New")
	}
}

func TestExecute(t *testing.T) {
	boom := errors.New("boom")
	canceled := &tools.Error{Tool: "fail", Code: "canceled", Message: "canceled"}

	r, err := registry.New(
		newFake("echo"),
		&fakeTool{
			def: llm.Tool{Name: "fail"},
			execute: func(context.Context, tools.Call) (tools.Result, error) {
				return tools.Result{}, boom
			},
		},
		&fakeTool{
			def: llm.Tool{Name: "cancel"},
			execute: func(context.Context, tools.Call) (tools.Result, error) {
				return tools.Result{}, canceled
			},
		},
		&fakeTool{
			def: llm.Tool{Name: "result_error"},
			execute: func(context.Context, tools.Call) (tools.Result, error) {
				return tools.Result{Content: "bad arguments", IsError: true}, nil
			},
		},
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	res, err := r.Execute(ctx, tools.Call{ID: "c1", Name: "echo", Arguments: json.RawMessage(`{"x":1}`)})
	if err != nil {
		t.Fatalf("Execute(echo): %v", err)
	}
	if res.Content != `echo:{"x":1}` {
		t.Fatalf("echo content = %q", res.Content)
	}

	_, err = r.Execute(ctx, tools.Call{ID: "c2", Name: "missing"})
	var toolErr *tools.Error
	if !errors.As(err, &toolErr) {
		t.Fatalf("missing tool error = %v, want *tools.Error", err)
	}
	if toolErr.Code != "not_found" || toolErr.Tool != "missing" || toolErr.CallID != "c2" {
		t.Fatalf("missing tool error = %+v", toolErr)
	}

	_, err = r.Execute(ctx, tools.Call{ID: "c3", Name: "fail"})
	toolErr = nil
	if !errors.As(err, &toolErr) {
		t.Fatalf("fail error = %v, want *tools.Error", err)
	}
	if toolErr.Code != "execution" || toolErr.Tool != "fail" || toolErr.CallID != "c3" || !errors.Is(err, boom) {
		t.Fatalf("fail error = %+v", toolErr)
	}

	_, err = r.Execute(ctx, tools.Call{ID: "c4", Name: "cancel"})
	toolErr = nil
	if !errors.As(err, &toolErr) {
		t.Fatalf("cancel error = %v, want *tools.Error", err)
	}
	if toolErr.Code != "canceled" || toolErr.Message != "canceled" || toolErr.CallID != "c4" {
		t.Fatalf("cancel error = %+v", toolErr)
	}

	res, err = r.Execute(ctx, tools.Call{ID: "c5", Name: "result_error"})
	if err != nil {
		t.Fatalf("Execute(result_error): %v", err)
	}
	if !res.IsError || res.Content != "bad arguments" {
		t.Fatalf("result_error = %+v", res)
	}
}

func TestConcurrentAccess(t *testing.T) {
	r, err := registry.New(newFake("shared"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var tool tools.Tool = newFake("shared")
			// 重复注册预期失败，但不应破坏已有注册。
			_ = r.Register(tool)
			_ = r.Register(newFake("extra"))
			_ = r.List()
			_ = r.Definitions()
			if _, err := r.Execute(ctx, tools.Call{Name: "shared"}); err != nil {
				t.Errorf("Execute: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if _, ok := r.Get("shared"); !ok {
		t.Fatal("shared tool missing after concurrent access")
	}
	if _, ok := r.Get("extra"); !ok {
		t.Fatal("extra tool missing after concurrent access")
	}
}
