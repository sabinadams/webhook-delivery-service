import { defineConfig } from "vite"
import react from "@vitejs/plugin-react"

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/users": "http://127.0.0.1:8080",
      "/webhooks": "http://127.0.0.1:8080",
      "/deliveries": "http://127.0.0.1:8080",
      "/healthz": "http://127.0.0.1:8080",
      "/sink": {
        target: "http://127.0.0.1:8089",
        rewrite: (path) => path.replace(/^\/sink/, ""),
      },
    },
  },
})
