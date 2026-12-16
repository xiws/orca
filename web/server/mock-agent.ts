import { randomUUID } from "node:crypto";
import type {
  BuiltInAgentCustomFactoryConfig,
  BuiltInAgentFactoryContext,
} from "@copilotkit/runtime/v2";
import { BuiltInAgent } from "@copilotkit/runtime/v2";

/**
 * 本地演示 agent（无大模型 API Key 时使用）。
 *
 * 它通过 BuiltInAgent 的 custom factory 直接产出 AG-UI 事件流，
 * 不调用任何大模型，用简单的规则演示：
 *   - 文本消息流（TEXT_MESSAGE_*）
 *   - 调用浏览器端前端工具（TOOL_CALL_*）
 *   - 读取 useAgentContext 传入的任务清单上下文
 *
 * 配置了模型 Key 后，server/index.ts 会改用真正的 BuiltInAgent。
 */

type AgentInput = BuiltInAgentFactoryContext["input"];

type MockEvent =
  | { type: "TEXT_MESSAGE_START"; messageId: string; role: "assistant" }
  | { type: "TEXT_MESSAGE_CONTENT"; messageId: string; delta: string }
  | { type: "TEXT_MESSAGE_END"; messageId: string }
  | { type: "TOOL_CALL_START"; toolCallId: string; toolCallName: string }
  | { type: "TOOL_CALL_ARGS"; toolCallId: string; delta: string }
  | { type: "TOOL_CALL_END"; toolCallId: string };

interface IncomingMessage {
  id?: string;
  role?: string;
  content?: unknown;
  toolCallId?: string;
}

interface PlannedToolCall {
  name: string;
  args: Record<string, unknown>;
}

const PRIORITY_LABEL: Record<string, string> = {
  high: "高",
  medium: "中",
  low: "低",
};

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function textOf(content: unknown): string {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) {
    return content
      .map((part) => {
        if (typeof part === "string") return part;
        if (
          part &&
          typeof part === "object" &&
          "text" in part &&
          typeof (part as { text: unknown }).text === "string"
        ) {
          return (part as { text: string }).text;
        }
        return "";
      })
      .join("");
  }
  return "";
}

function extractQuoted(text: string): string | null {
  const match = text.match(/[「“"'`《]([^」”"'`》]+)[」”"'`》]/);
  return match ? match[1].trim() : null;
}

function detectPriority(text: string): "high" | "medium" | "low" {
  if (/高优先级|高优先|紧急|important|high/i.test(text) && !/不高/.test(text)) {
    return "high";
  }
  if (/低优先级|低优先|low/i.test(text)) return "low";
  return "medium";
}

function extractAddedTitle(text: string): string {
  const quoted = extractQuoted(text);
  if (quoted) return quoted;

  const cleaned = text
    .replace(/^(请|帮我|麻烦|给我)?\s*/, "")
    .replace(/^(添加|新增|创建|新建|加)\s*(一个|一条|个)?\s*/, "")
    .replace(/^(高|中|低)?\s*优先级\s*/, "")
    .replace(/^(的)?\s*(任务|待办事项|待办)\s*[:：]?\s*/, "")
    .replace(/[。.!！?？]+$/, "")
    .trim();
  return cleaned || text.trim();
}

function extractTargetTitle(text: string): string {
  const quoted = extractQuoted(text);
  if (quoted) return quoted;

  const patterns = [
    /(?:把|将)\s*(.+?)\s*(?:标记为|标记成|设为|改为|置为)/,
    /(?:完成|删除|移除|去掉)\s*(.+?)(?:这个|这条|该)?(?:任务|待办)?[。.!！]*$/,
  ];
  for (const pattern of patterns) {
    const match = text.match(pattern);
    if (match && match[1].trim()) {
      return match[1].trim();
    }
  }
  return text.trim();
}

function lastUserText(messages: IncomingMessage[]): string {
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i].role === "user") return textOf(messages[i].content);
  }
  return "";
}

function trailingToolMessages(messages: IncomingMessage[]): IncomingMessage[] {
  let i = messages.length - 1;
  while (i >= 0 && messages[i].role === "tool") i--;
  return messages.slice(i + 1);
}

function summarizeToolResults(messages: IncomingMessage[]): string[] {
  return messages.map((message) => {
    const raw = textOf(message.content);
    try {
      const parsed = JSON.parse(raw) as { message?: unknown };
      if (typeof parsed.message === "string" && parsed.message) {
        return parsed.message;
      }
    } catch {
      // 不是 JSON，直接返回原文本
    }
    return raw || "工具已执行";
  });
}

function summarizeTaskContext(context: AgentInput["context"]): string | null {
  const entry = context.find((item) => item.description.includes("任务清单"));
  if (!entry) return null;

  try {
    const data = JSON.parse(entry.value) as {
      tasks?: Array<{ title?: unknown; priority?: unknown; done?: unknown }>;
    };
    const tasks = Array.isArray(data.tasks) ? data.tasks : [];
    if (tasks.length === 0) {
      return "当前任务清单是空的，没有任务。";
    }

    const open = tasks.filter((task) => !task.done);
    const done = tasks.filter((task) => task.done);
    const lines: string[] = [
      `当前任务清单共有 ${tasks.length} 个任务：进行中 ${open.length} 个，已完成 ${done.length} 个。`,
    ];

    if (open.length > 0) {
      lines.push("", "进行中：");
      for (const task of open) {
        const priority =
          typeof task.priority === "string" ? task.priority : "medium";
        lines.push(
          `- [${PRIORITY_LABEL[priority] ?? "中"}] ${String(task.title ?? "未命名任务")}`,
        );
      }
    }
    if (done.length > 0) {
      lines.push("", "已完成：");
      for (const task of done) {
        lines.push(`- ${String(task.title ?? "未命名任务")}`);
      }
    }
    return lines.join("\n");
  } catch {
    return null;
  }
}

function planToolCalls(userText: string): PlannedToolCall[] {
  const calls: PlannedToolCall[] = [];
  const quoted = extractQuoted(userText);

  const wantsAdd =
    /(添加|新增|创建|新建)/.test(userText) && /(任务|待办)/.test(userText);
  const wantsCleanup = /(清理|清除|清空)/.test(userText);

  if (wantsAdd) {
    calls.push({
      name: "add_task",
      args: {
        title: extractAddedTitle(userText),
        priority: detectPriority(userText),
      },
    });
    return calls;
  }

  // “把 X 标记为完成，然后清理已完成任务”这类组合指令
  if (wantsCleanup && /完成/.test(userText)) {
    if (quoted) {
      calls.push({ name: "complete_task", args: { title: quoted } });
    }
    calls.push({ name: "clear_completed_tasks", args: {} });
    return calls;
  }

  if (/(删除|移除|去掉)/.test(userText)) {
    calls.push({
      name: "delete_task",
      args: { title: extractTargetTitle(userText) },
    });
    return calls;
  }

  if (/(标记|设为|改为|标记为)?\s*(已完成|完成)|完成.*(任务|待办)/.test(userText)) {
    calls.push({
      name: "complete_task",
      args: { title: extractTargetTitle(userText) },
    });
    return calls;
  }

  if (wantsCleanup) {
    calls.push({ name: "clear_completed_tasks", args: {} });
    return calls;
  }

  return calls;
}

async function* emitText(text: string): AsyncGenerator<MockEvent> {
  const messageId = `mock-${randomUUID()}`;
  yield { type: "TEXT_MESSAGE_START", messageId, role: "assistant" };
  const chunkSize = 6;
  for (let i = 0; i < text.length; i += chunkSize) {
    yield {
      type: "TEXT_MESSAGE_CONTENT",
      messageId,
      delta: text.slice(i, i + chunkSize),
    };
    await sleep(10);
  }
  yield { type: "TEXT_MESSAGE_END", messageId };
}

async function* emitToolCalls(
  calls: PlannedToolCall[],
): AsyncGenerator<MockEvent> {
  for (const call of calls) {
    const toolCallId = `call_${randomUUID()}`;
    yield {
      type: "TOOL_CALL_START",
      toolCallId,
      toolCallName: call.name,
    };
    yield {
      type: "TOOL_CALL_ARGS",
      toolCallId,
      delta: JSON.stringify(call.args),
    };
    yield { type: "TOOL_CALL_END", toolCallId };
    await sleep(30);
  }
}

export async function* runMockAgent(
  input: AgentInput,
): AsyncGenerator<MockEvent> {
  const messages = input.messages as unknown as IncomingMessage[];
  const last = messages[messages.length - 1];

  // 前端工具已执行完成，本轮根据工具结果给出确认回复
  if (last && last.role === "tool") {
    const results = summarizeToolResults(trailingToolMessages(messages));
    const lines = results.map((result) => `• ${result}`).join("\n");
    yield* emitText(
      `已处理完成：\n${lines}\n\n（当前是本地演示 agent，未调用大模型。）`,
    );
    return;
  }

  const userText = lastUserText(messages).trim();

  if (!userText) {
    yield* emitText(
      "你好！我是 Orca 的本地演示助手。可以让我帮你添加、完成、删除或清理任务。",
    );
    return;
  }

  const planned = planToolCalls(userText);
  if (planned.length > 0) {
    yield* emitToolCalls(planned);
    return;
  }

  if (/(总结|进度|概况|哪些任务|任务列表|有什么任务|现在.*任务)/.test(userText)) {
    const summary = summarizeTaskContext(input.context);
    yield* emitText(
      summary ??
        "我没有拿到任务清单的上下文。请确认页面已经加载，然后再说一次「总结一下当前任务进度」。",
    );
    return;
  }

  if (/^(你好|您好|hi|hello|嗨|在吗)/i.test(userText)) {
    yield* emitText(
      [
        "你好！我是 Orca Copilot 的本地演示 agent（未配置大模型 API Key，回复由内置规则生成）。",
        "",
        "你可以试试：",
        "- 「添加一个高优先级任务：接入 Go Runtime」",
        "- 「把「接入 Go Runtime」标记为完成，然后清理所有已完成任务」",
        "- 「总结一下当前任务进度」",
        "",
        "在 web/.env 中配置 OPENAI_API_KEY（或 OPENAI_BASE_URL + COPILOT_MODEL）后重启，即可切换为真正的 BuiltInAgent。",
      ].join("\n"),
    );
    return;
  }

  yield* emitText(
    [
      `我收到了：「${userText}」`,
      "",
      "当前是本地演示 agent，还没有接入大模型，只能理解与任务清单相关的简单指令：",
      "- 添加任务：「添加一个高优先级任务：接入 Go Runtime」",
      "- 完成任务：「把「接入 Go Runtime」标记为完成」",
      "- 删除任务：「删除任务「补充前端工具的单元测试」」",
      "- 清理已完成任务：「清理所有已完成任务」",
      "- 总结进度：「总结一下当前任务进度」",
    ].join("\n"),
  );
}

export function createMockAgent(): BuiltInAgent {
  const factory: BuiltInAgentCustomFactoryConfig["factory"] = ({ input }) =>
    runMockAgent(input) as unknown as AsyncIterable<never>;

  return new BuiltInAgent({
    name: "Orca Mock Agent",
    type: "custom",
    factory,
  });
}
