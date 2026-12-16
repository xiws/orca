import type { Dispatch, SetStateAction } from "react";
import {
  ToolCallStatus,
  useAgentContext,
  useConfigureSuggestions,
  useFrontendTool,
} from "@copilotkit/react-core/v2";
import { z } from "zod";
import { PRIORITY_LABEL, type Priority, type Task } from "./tasks";

interface TaskToolsParams {
  tasks: Task[];
  setTasks: Dispatch<SetStateAction<Task[]>>;
}

const prioritySchema = z
  .enum(["low", "medium", "high"])
  .describe("优先级：high=高，medium=中，low=低");

const titleSchema = z.string().min(1).describe("任务标题，可传完整标题或其中一部分");

function findTask(tasks: Task[], query: string): Task | undefined {
  const q = query.trim().toLowerCase();
  if (!q) return undefined;
  return (
    tasks.find((t) => t.id === query) ??
    tasks.find((t) => t.title.toLowerCase() === q) ??
    tasks.find((t) => t.title.toLowerCase().includes(q)) ??
    tasks.find((t) => q.includes(t.title.toLowerCase()))
  );
}

function newTaskId(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) {
    return `task-${crypto.randomUUID()}`;
  }
  return `task-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

/** 工具 handler 返回对象会被序列化成 JSON 字符串，优先展示其中的 message */
function formatResult(result?: string): string | undefined {
  if (!result) return undefined;
  try {
    const parsed: unknown = JSON.parse(result);
    if (
      parsed &&
      typeof parsed === "object" &&
      "message" in parsed &&
      typeof (parsed as { message: unknown }).message === "string"
    ) {
      return (parsed as { message: string }).message;
    }
  } catch {
    // 不是 JSON，按原文展示
  }
  return result;
}

interface ToolCardProps {
  title: string;
  args: Record<string, unknown>;
  status: ToolCallStatus;
  result?: string;
}

/** 工具调用在聊天流中的展示卡片（生成式 UI 的最小示例） */
function ToolCallCard({ title, args, status, result }: ToolCardProps) {
  const statusText =
    status === ToolCallStatus.InProgress
      ? "准备参数…"
      : status === ToolCallStatus.Executing
        ? "正在执行…"
        : status === ToolCallStatus.Complete
          ? "已完成"
          : String(status);

  const priority = args.priority;
  const detail =
    typeof args.title === "string"
      ? `${args.title}${typeof priority === "string" && priority in PRIORITY_LABEL ? `（${PRIORITY_LABEL[priority as Priority]}优先级）` : ""}`
      : null;

  return (
    <div className={`tool-card tool-card--${statusText === "已完成" ? "done" : "running"}`}>
      <div className="tool-card__head">
        <span className="tool-card__icon">⚡</span>
        <span className="tool-card__title">{title}</span>
        <span className="tool-card__status">{statusText}</span>
      </div>
      {detail ? <div className="tool-card__detail">{detail}</div> : null}
      {formatResult(result) ? (
        <div className="tool-card__result">{formatResult(result)}</div>
      ) : null}
    </div>
  );
}

/**
 * 把任务清单的读写能力暴露给对话里的 agent：
 * - useAgentContext：把当前任务列表作为只读上下文送给 agent
 * - useFrontendTool：注册浏览器端可执行的工具，agent 调用后直接修改 React 状态
 * - useConfigureSuggestions：首屏快捷建议
 */
export function useTaskCopilotTools({ tasks, setTasks }: TaskToolsParams) {
  const stats = {
    total: tasks.length,
    open: tasks.filter((t) => !t.done).length,
    done: tasks.filter((t) => t.done).length,
  };

  useAgentContext({
    description: "当前任务清单数据（JSON 字符串）：tasks 为任务数组，stats 为统计信息",
    value: { tasks, stats },
  });

  useConfigureSuggestions({
    suggestions: [
      {
        title: "添加任务",
        message: "帮我添加一个高优先级任务：把 Copilot runtime 接入 Go 项目",
      },
      {
        title: "完成并清理",
        message: "把「接入 Go Runtime」标记为完成，然后清理所有已完成任务",
      },
      {
        title: "总结进度",
        message: "总结一下当前任务的进度",
      },
    ],
    available: "before-first-message",
  });

  useFrontendTool(
    {
      name: "add_task",
      description:
        "向任务清单添加一个新任务。当用户要求新增、记录或创建待办事项时调用。",
      parameters: z.object({
        title: titleSchema,
        priority: prioritySchema.default("medium"),
      }),
      handler: async ({ title, priority }) => {
        const task: Task = {
          id: newTaskId(),
          title: title.trim(),
          priority: priority ?? "medium",
          done: false,
          createdAt: new Date().toISOString(),
        };
        setTasks((prev) => [task, ...prev]);
        return {
          ok: true,
          message: `已添加任务「${task.title}」（${PRIORITY_LABEL[task.priority]}优先级）`,
          task,
        };
      },
      render: ({ args, status, result }) => (
        <ToolCallCard title="添加任务" args={args as Record<string, unknown>} status={status} result={result} />
      ),
    },
    [tasks],
  );

  useFrontendTool(
    {
      name: "complete_task",
      description:
        "把一个任务标记为已完成。只需传入任务标题（完整标题或能唯一匹配的片段）。",
      parameters: z.object({ title: titleSchema }),
      handler: async ({ title }) => {
        const target = findTask(tasks, title);
        if (!target) {
          return { ok: false, message: `没有找到与「${title}」匹配的任务` };
        }
        if (target.done) {
          return { ok: true, message: `任务「${target.title}」已经是完成状态` };
        }
        setTasks((prev) =>
          prev.map((t) => (t.id === target.id ? { ...t, done: true } : t)),
        );
        return { ok: true, message: `已完成任务「${target.title}」` };
      },
      render: ({ args, status, result }) => (
        <ToolCallCard title="完成任务" args={args as Record<string, unknown>} status={status} result={result} />
      ),
    },
    [tasks],
  );

  useFrontendTool(
    {
      name: "delete_task",
      description: "按标题删除一个任务。",
      parameters: z.object({ title: titleSchema }),
      handler: async ({ title }) => {
        const target = findTask(tasks, title);
        if (!target) {
          return { ok: false, message: `没有找到与「${title}」匹配的任务` };
        }
        setTasks((prev) => prev.filter((t) => t.id !== target.id));
        return { ok: true, message: `已删除任务「${target.title}」` };
      },
      render: ({ args, status, result }) => (
        <ToolCallCard title="删除任务" args={args as Record<string, unknown>} status={status} result={result} />
      ),
    },
    [tasks],
  );

  useFrontendTool(
    {
      name: "clear_completed_tasks",
      description: "一次性清理所有已完成的任务。",
      parameters: z.object({}),
      handler: async () => {
        const removed = tasks.filter((t) => t.done).length;
        if (removed === 0) {
          return { ok: true, message: "当前没有已完成的任务需要清理" };
        }
        setTasks((prev) => prev.filter((t) => !t.done));
        return { ok: true, message: `已清理 ${removed} 个已完成任务` };
      },
      render: ({ status, result }) => (
        <ToolCallCard title="清理已完成任务" args={{}} status={status} result={result} />
      ),
    },
    [tasks],
  );
}
