# Orca × CopilotKit Demo

在 `web/` 下用 **CopilotKit v2（1.93.0，AG-UI 协议）** 搭的一个可运行 demo：一个全屏对话界面，对话里的 Copilot 可以直接调用前端工具操作用户浏览器里的任务清单。同时提供两套 runtime，方便后续把 CopilotKit 嵌入 Go 项目：

- `server/`：Node.js 版官方 runtime（`@copilotkit/runtime/v2`，`BuiltInAgent` + 前端工具 + 服务端工具）。没有配置模型 API Key 时会自动切换为内置的本地演示 agent，开箱即可体验。
- `runtime-go/`：纯 Go 标准库实现的 CopilotKit Runtime 协议（`/info` + `/agent/:id/run` 的 AG-UI SSE 流），演示如何不依赖 Node.js 把 runtime 嵌进 Go `net/http` 服务。

## 目录结构

```text
web/
├── index.html
├── vite.config.ts              # Vite 配置，开发代理 /api/copilotkit -> Node runtime
├── tsconfig.json
├── .env.example                # 环境变量示例（复制为 .env 使用）
├── src/
│   ├── main.tsx                # 入口，引入 @copilotkit/react-core/v2/styles.css
│   ├── App.tsx                 # CopilotKitProvider 入口
│   ├── ChatPage.tsx            # 全屏对话界面（CopilotChat + 欢迎屏 + 新对话）
│   ├── useTaskCopilotTools.tsx # useFrontendTool / useAgentContext / useConfigureSuggestions
│   ├── tasks.ts                # 任务类型与初始数据
│   └── index.css
├── public/favicon.svg
├── server/
│   ├── index.ts                # Node runtime：/api/copilotkit，BuiltInAgent 或本地演示 agent
│   └── mock-agent.ts           # 无 API Key 时的规则 agent（BuiltInAgent custom factory）
└── runtime-go/
    ├── main.go                 # Go HTTP 服务、CORS、SSE 写出
    ├── protocol.go             # /info 响应与 AG-UI 请求/事件类型
    └── agent.go                # Go 版本地规则 agent（与 mock-agent.ts 对应）
```

## 快速开始

需要 Node.js 20+（本仓库验证环境为 Node 24）。

```bash
cd web
npm install
cp .env.example .env   # 可选：不配置也能跑（自动使用本地演示 agent）
npm run dev            # 同时启动 Node runtime(8200) 和 Vite(5173)
```

打开 <http://localhost:5173>，直接进入对话界面，在输入框里发消息即可。试试：

- `添加一个高优先级任务：接入 Go Runtime`
- `把「接入 Go Runtime」标记为完成，然后清理所有已完成任务`
- `总结一下当前任务进度`

### 接入真实大模型

在 `web/.env` 中配置（只给服务端使用，不会进入浏览器）：

```dotenv
# 默认 openai:gpt-4o-mini
COPILOT_MODEL=openai:gpt-4o-mini
OPENAI_API_KEY=sk-...
```

使用任意 OpenAI 兼容服务（DeepSeek、OpenRouter、Ollama 等）：

```dotenv
COPILOT_MODEL=openai:deepseek-chat
OPENAI_API_KEY=sk-...
OPENAI_BASE_URL=https://api.deepseek.com/v1
```

Anthropic / Google 同理：`COPILOT_MODEL=anthropic:...` 配 `ANTHROPIC_API_KEY`，或 `google:...` 配 `GOOGLE_API_KEY`。

未检测到对应 Key（或 `COPILOT_MOCK=1`）时，runtime 使用 `server/mock-agent.ts` 中的本地规则 agent：不调用大模型，通过 `BuiltInAgent({ type: "custom", factory })` 直接产出 AG-UI 事件流，仍能演示文本流式回复、前端工具调用和上下文读取。

### 常用脚本

- `npm run dev`：同时启动 Node runtime 与 Vite（`concurrently`）
- `npm run dev:runtime`：只启动 Node runtime（`tsx watch server/index.ts`，默认 8200）
- `npm run dev:web`：只启动 Vite（默认 5173，`/api/copilotkit` 代理到 8200）
- `npm run build`：`tsc --noEmit` + `vite build`，产物在 `dist/`
- `npm run go:runtime`：在仓库根目录执行 `go run ./web/runtime-go`（默认监听 8300）
- `npm run typecheck`：仅类型检查

### 切换到 Go 版 runtime

开发时让 Vite 直连 Go runtime（两者不同源，Go 端已带 CORS）：

```bash
# 终端 1：从 web/ 目录启动 Go runtime（监听 8300）
npm run go:runtime

# 终端 2：从 web/ 目录启动前端，并指定绝对 runtimeUrl
VITE_COPILOT_RUNTIME_URL=http://127.0.0.1:8300/api/copilotkit npm run dev:web
```

也可以在 `web/.env` 里设置 `VITE_COPILOT_RUNTIME_URL=http://127.0.0.1:8300/api/copilotkit`（`VITE_*` 会暴露给浏览器，不要放密钥）。

## Demo 演示了什么

- **前端工具**（`src/useTaskCopilotTools.tsx`）：`useFrontendTool` 注册 `add_task`、`complete_task`、`delete_task`、`clear_completed_tasks`。工具在浏览器里执行，直接修改 React 状态，agent 调用后对话流里的工具卡片立即更新结果。
- **对话界面**（`src/ChatPage.tsx`）：使用 CopilotKit v2 的 `CopilotChat` 组件铺满页面，自定义了欢迎屏、中文文案与深色主题，右上角「新对话」可清空当前对话。
- **只读上下文**：`useAgentContext` 把 `{ tasks, stats }` 作为上下文送给 agent（到达 agent 时 `value` 是 JSON 字符串）。本地演示 agent 的「总结进度」就是解析它得到的。
- **工具调用渲染**：每个 `useFrontendTool` 带 `render` 组件，在聊天流里显示执行状态卡片和结果。
- **快捷建议**：`useConfigureSuggestions` 提供首屏建议。
- **服务端工具**（`server/index.ts`）：`defineTool` 定义 `get_server_time`，展示 BuiltInAgent 的服务端工具调用（使用真实模型时可体验）。
- **两套运行时实现同一套协议**：Node runtime 与 Go runtime 与前端交互的 HTTP 接口完全一致，前端只改 `runtimeUrl` 即可切换。

## 前端与 Runtime 的协议边界

CopilotKit v2 的前端通过 `GET {basePath}/info` 发现 agent，然后调用多路由接口（默认 `mode: "sse"`）。本项目依赖的最小协议如下：

```text
GET  /api/copilotkit/info
     返回 runtime 信息，例如：
     { "version": "...", "agents": { "default": { "name": "...", "capabilities": {...} } },
       "mode": "sse", "threadEndpoints": {...}, ... }

POST /api/copilotkit/agent/{agentId}/run
     请求体：AG-UI RunAgentInput
     { "threadId": "...", "runId": "...", "state": {...}, "messages": [...],
       "tools": [...], "context": [{"description": "...", "value": "..."}], "forwardedProps": {...} }

     响应：text/event-stream，每条事件一帧 `data: <json>\n\n`
     RUN_STARTED（runtime 负责）
     TEXT_MESSAGE_START / TEXT_MESSAGE_CONTENT / TEXT_MESSAGE_END
     TOOL_CALL_START / TOOL_CALL_ARGS / TOOL_CALL_END
     RUN_FINISHED（runtime 负责）
```

要点：

- runtime 负责在事件流外包裹 `RUN_STARTED` 和 `RUN_FINISHED`；agent 只产出中间事件。
- agent 发出 `TOOL_CALL_*` 后，前端执行对应前端工具，然后自动发起下一次 `POST .../run`，消息列表末尾带上 `role: "tool"` 的结果消息（`content` 是工具返回值序列化后的字符串）。agent 根据 tool 消息继续回复即可。
- `useAgentContext` 的 `value` 在线上始终是 JSON 字符串。
- `messages[].content` 可能是字符串，也可能是内容分片数组（`[{ type: "text", text: "..." }]`），两端实现都要兼容。
- Node runtime 还提供 `/agent/:id/connect`、`/agent/:id/stop/:threadId`、`/threads` 等接口；Go 版 demo 只实现了前端实际使用的 `/info` 和 `/agent/default/run`，并在 `/info` 中通过 `threadEndpoints` 告知前端不提供线程列表。需要续聊/重连时再按需补 `connect` 与内存线程存储。

## 如何嵌入 Go 项目

### 方案 A：在 Go 里直接实现 Runtime 协议（推荐用于单进程 Go 服务）

`web/runtime-go/` 就是一个可复制的模板，只依赖 Go 标准库：

1. 把 `protocol.go`、`agent.go`、`main.go` 中的 HTTP 处理逻辑移到你的 `internal/copilot` 包（把 `main()` 替换成 `Register(mux *http.ServeMux)` 之类的入口）。
2. 在 `runDemoAgent` 中接入你自己的逻辑：调用 LLM、查询数据库，或把请求转发给已有的 agent 服务。规则实现可以完全替换，只要按 AG-UI 协议写出事件即可。
3. 前端 `npm run build` 后，把 `web/dist` 用 `//go:embed` 或静态文件服务与 `/api/copilotkit` 挂在同一个 Go 服务下，保持同源，避免额外的 CORS 配置。
4. 前端 `runtimeUrl` 保持默认的 `/api/copilotkit` 即可。

### 方案 B：Go 反向代理到 Node runtime

如果希望继续使用官方 `BuiltInAgent`（或 LangGraph 等框架适配器），可以保留 `server/` 作为侧车进程，让 Go 服务把 `/api/copilotkit/*` 反向代理到 Node runtime。前端不需要任何改动。代价是部署时需要同时运行 Node 进程。

### 方案 C：Go 只做 AG-UI agent，TS runtime 负责路由

Node runtime 中用 `new HttpAgent({ url: "http://your-go-service/agent" })` 注册 Go 实现的 AG-UI agent，runtime 负责发现、路由、SSE 转发。此时 Go 服务只需响应 `POST /`（RunAgentInput）并返回 AG-UI SSE 事件流，前端仍然连 Node runtime。

### 关于官方 Go runtime

CopilotKit 官方文档中的 Python / Go / Ruby / C# runtime SDK 目前需要搭配 CopilotKit Intelligence（需要项目和 API Key）。本 demo 选择直接实现前端实际调用的 AG-UI HTTP + SSE 协议，不依赖 Intelligence；如果后续需要持久化线程、Inspector 高级功能等，再评估接入 Intelligence。

## 已验证

- `npm run typecheck`、`npm run build`（Node 24 / TypeScript 7 / Vite 8）通过。
- Node runtime（无 Key，本地演示 agent）：`/info`、添加任务（工具调用事件）、工具结果 follow-up、上下文总结、组合指令（完成 + 清理）均正常。
- Go runtime（`go build ./web/runtime-go`）：`/info` 与 `/agent/default/run` 的 SSE 事件流正常，无跨域问题。
- Chrome 无头浏览器端到端：分别直连 Node runtime 与 Go runtime 时，页面加载、对话发送、`add_task` 前端工具调用与工具卡片渲染、上下文总结、新对话清空全部通过，无控制台错误或失败请求；桌面与移动端视口均无横向溢出。
