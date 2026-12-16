import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const runtimeOrigin = `http://127.0.0.1:${env.COPILOT_PORT || "8200"}`;

  return {
    plugins: [react()],
    server: {
      port: 5173,
      proxy: {
        // 开发时把 /api/copilotkit 代理到本地 Node runtime（server/index.ts）。
        // 把 VITE_COPILOT_RUNTIME_URL 设成绝对地址（如 Go runtime）时不会走这里。
        "/api/copilotkit": {
          target: runtimeOrigin,
          changeOrigin: true,
        },
      },
    },
  };
});
