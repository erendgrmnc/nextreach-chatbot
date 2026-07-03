import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Build straight into the Go embed directory: one binary serves everything.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "../internal/web/dist",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": "http://localhost:8080",
    },
  },
});
