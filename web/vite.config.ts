import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The build goes into the Go package that embeds it (go:embed web).
// In development, `npm run dev` proxies the API and the WebSockets to the Go
// server on :8080.
const backend = "http://localhost:8080";

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "../internal/server/web",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": backend,
      "/health": backend,
      "/ws": { target: backend, ws: true },
      "/dialogue/ws": { target: backend, ws: true },
    },
  },
});
