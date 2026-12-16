import { CopilotKitProvider } from "@copilotkit/react-core/v2";
import { ChatPage } from "./ChatPage";

export const runtimeUrl =
  import.meta.env.VITE_COPILOT_RUNTIME_URL?.trim() || "/api/copilotkit";

export default function App() {
  return (
    <CopilotKitProvider runtimeUrl={runtimeUrl} enableInspector={false}>
      <ChatPage />
    </CopilotKitProvider>
  );
}
