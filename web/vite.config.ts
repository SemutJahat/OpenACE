import { defineConfig } from "vitest/config"
import react from "@vitejs/plugin-react"
import tailwindcss from "@tailwindcss/vite"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    // No @types/node here: build the absolute src path from import.meta.url.
    alias: { "@": decodeURIComponent(new URL("./src", import.meta.url).pathname) },
  },
  server: {
    proxy: {
      "/api": { target: "http://127.0.0.1:7878", ws: true },
    },
  },
  test: { environment: "node" },
})
