import { useState, type ReactElement } from "react";
import { CopilotChat, useAgent } from "@copilotkit/react-core/v2";
import { INITIAL_TASKS, type Task } from "./tasks";
import { useTaskCopilotTools } from "./useTaskCopilotTools";

// 覆盖 CopilotKit 内置组件的英文文案，让整个对话界面统一使用中文
const CHAT_LABELS = {
  welcomeMessageText: "和 Orca 聊聊吧",
  chatInputPlaceholder: "给 Orca 发消息…",
  chatDisclaimerText: "Orca 可能会出错，请核对重要信息。",
  chatInputToolbarSendButtonLabel: "发送",
  chatInputToolbarStopButtonLabel: "停止",
  chatInputToolbarAddButtonLabel: "添加附件",
  chatInputToolbarToolsButtonLabel: "工具",
  chatInputSlashMenuLabel: "快捷指令",
  chatInputSlashMenuEmptyText: "没有可用指令",
  chatScrollToBottomLabel: "滚动到底部",
  chatConnectingLabel: "正在加载对话",
  reasoningMessageThinkingLabel: "思考中…",
  assistantMessageToolbarCopyMessageLabel: "复制",
  assistantMessageToolbarCopyCodeLabel: "复制代码",
  assistantMessageToolbarCopyCodeCopiedLabel: "已复制",
  assistantMessageToolbarRegenerateLabel: "重新生成",
  assistantMessageToolbarThumbsUpLabel: "回答不错",
  assistantMessageToolbarThumbsDownLabel: "回答不好",
  assistantMessageFeedbackCommentPlaceholder: "补充说明（可选）",
  assistantMessageFeedbackCommentSubmitLabel: "提交反馈",
  userMessageToolbarCopyMessageLabel: "复制",
  userMessageToolbarEditMessageLabel: "编辑",
};

interface WelcomeScreenProps {
  input: ReactElement;
  suggestionView: ReactElement;
}

/** 首屏欢迎界面：品牌标识 + 标题 + 输入框 + 快捷建议 */
function WelcomeScreen({ input, suggestionView }: WelcomeScreenProps) {
  return (
    <div className="welcome">
      <div className="welcome__mark" aria-hidden="true">
        O
      </div>
      <h2 className="welcome__title">和 Orca 聊聊吧</h2>
      <p className="welcome__subtitle">
        直接说出你想做的事，或者从下面的示例开始。
      </p>
      <div className="welcome__input">{input}</div>
      <div className="welcome__suggestions">{suggestionView}</div>
    </div>
  );
}

export function ChatPage() {
  const [tasks, setTasks] = useState<Task[]>(INITIAL_TASKS);
  useTaskCopilotTools({ tasks, setTasks });

  const { agent } = useAgent();
  const [sessionKey, setSessionKey] = useState(0);

  const startNewConversation = () => {
    if (agent.isRunning) return;
    agent.setMessages([]);
    setSessionKey((key) => key + 1);
  };

  return (
    <main className="chat-shell">
      <header className="chat-header">
        <div className="brand">
          <span className="brand__mark" aria-hidden="true">
            O
          </span>
          <div className="brand__text">
            <span className="brand__name">Orca</span>
            <span className="brand__sub">AI 助手</span>
          </div>
        </div>
        <button type="button" className="new-chat" onClick={startNewConversation}>
          新对话
        </button>
      </header>

      <section className="chat-panel" aria-label="对话">
        <CopilotChat
          key={sessionKey}
          className="chat-surface"
          labels={CHAT_LABELS}
          welcomeScreen={WelcomeScreen}
        />
      </section>
    </main>
  );
}
