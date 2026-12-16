import { createServer } from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { config as loadEnv } from "dotenv";
import { z } from "zod";
import {
  BuiltInAgent,
  CopilotRuntime,
  InMemoryAgentRunner,
  defineTool,
} from "@copilotkit/runtime/v2";
import { createCopilotNodeListener } from "@copilotkit/runtime/v2/node";
import { createMockAgent } from "./mock-agent";

// 从 web/.env 加载配置（不覆盖已经存在的进程环境变量）
loadEnv({
  path: path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../.env"),
  quiet: true,
});

process.env.COPILOTKIT_TELEMETRY_DISABLED ??= "true";

const PORT = Number(process.env.COPILOT_PORT || 8200);
const BASE_PATH = "/api/copilotkit";
const MODEL = process.env.COPILOT_MODEL?.trim() || "openai:gpt-4o-mini";

const SYSTEM_PROMPT = `你是 Orca 智能助手，用简体中文回答。

你可以调用前端工具操作用户浏览器里的任务清单：
- add_task：添加一个新任务
- complete_task：按标题把任务标记为已完成
- delete_task：按标题删除任务
- clear_completed_tasks：清理所有已完成任务

你还可以调用 get_server_time 获取服务端当前时间。

用户当前的任务清单会通过上下文提供给你。当用户要求操作任务时，直接调用对应工具，不要只口头答应。回答要简短、清晰。`;

const getServerTime = defineTool({
  name: "get_server_time",
  description:
    "获取 Orca 服务端当前时间（ISO 8601 字符串与 UTC 时区）。当用户询问当前时间、日期或需要时间信息时调用。",
  parameters: z.object({}),
  execute: async () => ({
    iso: new Date().toISOString(),
    timezone: "UTC",
  }),
});

function providerKeyPresent(model: string): boolean {
  const provider = model.split(/[:/]/)[0]?.toLowerCase();
  switch (provider) {
    case "anthropic":
      return Boolean(process.env.ANTHROPIC_API_KEY);
    case "google":
      return Boolean(process.env.GOOGLE_API_KEY);
    case "minimax":
      return Boolean(process.env.MINIMAX_API_KEY);
    case "openai":
    default:
      return Boolean(process.env.OPENAI_API_KEY);
  }
}

const forceMock =
  process.env.COPILOT_MOCK === "1" || process.env.COPILOT_MOCK === "true";
const useMock = forceMock || !providerKeyPresent(MODEL);

const agent = useMock
  ? createMockAgent()
  : new BuiltInAgent({
      name: "Orca Assistant",
      model: MODEL,
      prompt: SYSTEM_PROMPT,
      tools: [getServerTime],
      maxSteps: 4,
    });

const runtime = new CopilotRuntime({
  agents: { default: agent },
  // 给线程接口一个稳定的演示用户，避免 /threads 路由返回 403
  identifyUser: () => ({ id: "demo-user", name: "Demo User" }),
  runner: new InMemoryAgentRunner(),
});

const server = createServer(
  createCopilotNodeListener({
    runtime,
    basePath: BASE_PATH,
    cors: true,
  }),
);

const baseUrl = `http://localhost:${PORT}${BASE_PATH}`;

server.listen(PORT, () => {
  console.log("──────────────────────────────────────────────────────");
  console.log(`  Orca Copilot Runtime (Node) 已启动`);
  console.log(`  地址: ${baseUrl}`);
  console.log(`  信息: ${baseUrl}/info`);
  if (useMock) {
    console.log("  Agent: 本地演示 agent（规则回复，不调用大模型）");
    console.log(
      "  提示: 在 web/.env 配置 OPENAI_API_KEY（或 OPENAI_BASE_URL + COPILOT_MODEL）后重启可切换真实模型",
    );
  } else {
    console.log(`  Agent: BuiltInAgent (${MODEL})`);
    if (process.env.OPENAI_BASE_URL) {
      console.log(`  OPENAI_BASE_URL: ${process.env.OPENAI_BASE_URL}`);
    }
  }
  console.log("──────────────────────────────────────────────────────");
});

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    server.close(() => process.exit(0));
  });
}
