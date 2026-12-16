/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Copilot Runtime 地址，默认 /api/copilotkit（同源或 Vite 代理） */
  readonly VITE_COPILOT_RUNTIME_URL?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
