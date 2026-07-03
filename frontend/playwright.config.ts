import { defineConfig } from "@playwright/test";

// E2E runs against the local Docker deployment (scripts/deploy-local) with the
// keyless mock adapter, so every conversation turn is deterministic.
export default defineConfig({
  testDir: "./e2e",
  retries: 0,
  use: {
    baseURL: "http://localhost:8080",
    trace: "off",
  },
  projects: [
    {
      name: "msedge",
      // Edge is installed locally; the msedge channel avoids browser downloads.
      use: { channel: "msedge" },
    },
  ],
});
