export type Priority = "low" | "medium" | "high";

// 使用 type 而非 interface：CopilotKit 的 JsonSerializable 需要隐式索引签名
export type Task = {
  id: string;
  title: string;
  priority: Priority;
  done: boolean;
  createdAt: string;
};

export const PRIORITY_LABEL: Record<Priority, string> = {
  high: "高",
  medium: "中",
  low: "低",
};

export const INITIAL_TASKS: Task[] = [
  {
    id: "task-1",
    title: "设计 Demo 页面结构",
    priority: "high",
    done: true,
    createdAt: "2026-12-16T09:00:00.000Z",
  },
  {
    id: "task-2",
    title: "接入 Go Runtime",
    priority: "high",
    done: false,
    createdAt: "2026-12-16T09:10:00.000Z",
  },
  {
    id: "task-3",
    title: "整理 CopilotKit 嵌入文档",
    priority: "medium",
    done: false,
    createdAt: "2026-12-16T09:20:00.000Z",
  },
  {
    id: "task-4",
    title: "补充前端工具的单元测试",
    priority: "low",
    done: false,
    createdAt: "2026-12-16T09:30:00.000Z",
  },
];
