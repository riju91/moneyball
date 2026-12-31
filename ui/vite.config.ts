/// <reference types="vitest" />
import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig(({ mode }) => {
  if (mode === "mobile") {
    // the native apps talk to a deployed API, so its address must be known at build time
    const url = loadEnv(mode, process.cwd(), "VITE_").VITE_API_BASE_URL ?? "";
    // https only, except plain http to this machine for trying the build against a local backend
    if (!/^(https:\/\/[^/]+|http:\/\/(localhost|127\.0\.0\.1)(:\d+)?)/.test(url) || url.includes("YOUR-APP") || url.includes("moneyball-example")) {
      throw new Error("Mobile build needs VITE_API_BASE_URL=https://<your-app>.onrender.com in ui/.env.mobile (see .env.mobile.example)");
    }
  }
  return {
    plugins: [react()],
    server: {
      port: 5173,
      // forward API calls to the Go backend during development
      proxy: { "/api": { target: process.env.VITE_API_TARGET ?? "http://localhost:8080", changeOrigin: true } },
    },
    test: { environment: "jsdom", globals: true, setupFiles: ["./src/test/setup.ts"] },
  };
});
