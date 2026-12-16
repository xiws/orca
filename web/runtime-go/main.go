// Command runtime-go 是一个用 Go 标准库实现的 CopilotKit Runtime 协议示例。
//
// 它实现了 CopilotKit v2（AG-UI 协议）多路由模式里前端真正会用到的接口：
//
//	GET  /api/copilotkit/info
//	POST /api/copilotkit/agent/{agentId}/run      （SSE 事件流）
//
// 目的是演示：不依赖 Node.js runtime，也可以把 CopilotKit runtime 嵌进 Go 服务。
// 演示 agent 使用本地规则回复，不调用大模型；生产环境可以在 runAgent 中接入
// 自己的 LLM 或转发给远程 AG-UI agent。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	basePath        = "/api/copilotkit"
	defaultAgentKey = "default"
	defaultPort     = "8300"
)

func main() {
	port := os.Getenv("COPILOT_GO_PORT")
	if port == "" {
		port = defaultPort
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET "+basePath+"/info", handleInfo)
	mux.HandleFunc("POST "+basePath+"/agent/{agentId}/run", handleRun)
	mux.HandleFunc("POST "+basePath+"/agent/{agentId}/connect", handleConnect)
	mux.HandleFunc("POST "+basePath+"/agent/{agentId}/stop/{threadId}", handleStop)

	addr := ":" + port
	log.Printf("Orca Copilot Runtime (Go) 已启动: http://localhost:%s%s", port, basePath)
	log.Printf("Agent 信息: http://localhost:%s%s/info", port, basePath)
	log.Printf("提示: 这是本地规则演示 agent；支持 /info 与 /agent/:id/run（AG-UI SSE）")

	server := &http.Server{
		Addr:              addr,
		Handler:           withCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			allowHeaders := r.Header.Get("Access-Control-Request-Headers")
			if allowHeaders == "" {
				allowHeaders = "Content-Type, Authorization"
			}
			w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, buildRuntimeInfo("Orca Go Agent"))
}

func handleConnect(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func handleStop(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func handleRun(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("agentId")
	if agentID != defaultAgentKey {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": fmt.Sprintf("agent %q not found", agentID),
		})
		return
	}

	var input RunAgentInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid RunAgentInput: " + err.Error(),
		})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "streaming is not supported by this ResponseWriter",
		})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	stream := &sseWriter{w: w, flusher: flusher}

	// CopilotKit / AG-UI：RUN_STARTED / RUN_FINISHED 由 runtime 负责包裹
	if !stream.send(map[string]any{
		"type":            "RUN_STARTED",
		"threadId":        input.ThreadID,
		"runId":           input.RunID,
		"protocolVersion": "1.0",
		"input":           input,
	}) {
		return
	}

	runDemoAgent(r.Context(), stream, input)

	stream.send(map[string]any{
		"type":     "RUN_FINISHED",
		"threadId": input.ThreadID,
		"runId":    input.RunID,
	})
}

func runDemoAgent(ctx context.Context, stream *sseWriter, input RunAgentInput) {
	messages := input.Messages
	if len(messages) > 0 && messages[len(messages)-1].Role == "tool" {
		results := summarizeToolResults(trailingToolMessages(messages))
		lines := make([]string, 0, len(results))
		for _, result := range results {
			lines = append(lines, "• "+result)
		}
		stream.textStream(ctx, fmt.Sprintf(
			"已处理完成：\n%s\n\n（当前是 Go 版本地演示 agent，未调用大模型。）",
			strings.Join(lines, "\n"),
		))
		return
	}

	userText := strings.TrimSpace(lastUserText(messages))
	if userText == "" {
		stream.textStream(ctx, "你好！我是 Orca 的 Go 版演示助手。可以让我帮你添加、完成、删除或清理任务。")
		return
	}

	if planned := planToolCalls(userText); len(planned) > 0 {
		for _, call := range planned {
			stream.toolCall(ctx, call.Name, call.Args)
		}
		return
	}

	if reSummary.MatchString(userText) {
		if summary, ok := summarizeTaskContext(input.Context); ok {
			stream.textStream(ctx, summary)
		} else {
			stream.textStream(ctx, "我没有拿到任务清单的上下文。请确认页面已经加载，然后再说一次「总结一下当前任务进度」。")
		}
		return
	}

	if reGreeting.MatchString(userText) {
		stream.textStream(ctx, strings.Join([]string{
			"你好！我是 Orca Copilot 的 Go 版本地演示 agent（未配置大模型，回复由内置规则生成）。",
			"",
			"你可以试试：",
			"- 「添加一个高优先级任务：接入 Go Runtime」",
			"- 「把「接入 Go Runtime」标记为完成，然后清理所有已完成任务」",
			"- 「总结一下当前任务进度」",
			"",
			"这个 Go 服务实现了 CopilotKit Runtime 的 /info 与 /agent/:id/run（AG-UI SSE）协议，",
			"前端只需要把 runtimeUrl 指向它即可。",
		}, "\n"))
		return
	}

	stream.textStream(ctx, strings.Join([]string{
		fmt.Sprintf("我收到了：「%s」", userText),
		"",
		"当前是 Go 版本地演示 agent，只能理解与任务清单相关的简单指令：",
		"- 添加任务：「添加一个高优先级任务：接入 Go Runtime」",
		"- 完成任务：「把「接入 Go Runtime」标记为完成」",
		"- 删除任务：「删除任务「补充前端工具的单元测试」」",
		"- 清理已完成任务：「清理所有已完成任务」",
		"- 总结进度：「总结一下当前任务进度」",
	}, "\n"))
}

type sseWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// send 以 SSE data 帧写出一条 AG-UI 事件；写入失败（例如客户端断开）时返回 false。
func (s *sseWriter) send(event map[string]any) bool {
	payload, err := json.Marshal(event)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", payload); err != nil {
		return false
	}
	s.flusher.Flush()
	return true
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *sseWriter) textStream(ctx context.Context, text string) {
	messageID := newID("mock")
	if !s.send(map[string]any{
		"type":      "TEXT_MESSAGE_START",
		"messageId": messageID,
		"role":      "assistant",
	}) {
		return
	}

	runes := []rune(text)
	const chunkSize = 6
	for i := 0; i < len(runes); i += chunkSize {
		end := i + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		if !s.send(map[string]any{
			"type":      "TEXT_MESSAGE_CONTENT",
			"messageId": messageID,
			"delta":     string(runes[i:end]),
		}) {
			return
		}
		if !sleepCtx(ctx, 12*time.Millisecond) {
			return
		}
	}

	s.send(map[string]any{
		"type":      "TEXT_MESSAGE_END",
		"messageId": messageID,
	})
}

func (s *sseWriter) toolCall(ctx context.Context, name string, args map[string]any) {
	toolCallID := newID("call")
	if !s.send(map[string]any{
		"type":         "TOOL_CALL_START",
		"toolCallId":   toolCallID,
		"toolCallName": name,
	}) {
		return
	}
	if !s.send(map[string]any{
		"type":       "TOOL_CALL_ARGS",
		"toolCallId": toolCallID,
		"delta":      mustJSON(args),
	}) {
		return
	}
	s.send(map[string]any{
		"type":       "TOOL_CALL_END",
		"toolCallId": toolCallID,
	})
	sleepCtx(ctx, 30*time.Millisecond)
}
