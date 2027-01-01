/// <reference types="vitest" />
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig(() => {
  return {
    plugins: [react()],
    server: {
      port: 5173,
      // forward API calls to the Go backend during development. The pattern is anchored on "/api/" so that
      // UI routes which merely start with "/api" (such as /api-keys) are still served by the app.
      proxy: { "^/api/": { target: process.env.VITE_API_TARGET ?? "http://localhost:8080", changeOrigin: true } },
    },
    test: { environment: "jsdom", globals: true, setupFiles: ["./src/test/setup.ts"] },
  };
});
