import { defineConfig, devices } from "@playwright/test";

// `npm run test:e2e` builds an instrumented bundle first, then runs:
//  - "ui": every UI element against a mocked API (e2e/mock-api.ts), served by `vite preview`
//  - "integration": a short flow against the real Go backend (e2e/start-backend.sh)
export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? "github" : "list",
  use: {
    trace: "retain-on-failure",
    ...devices["Desktop Chrome"],
  },
  projects: [
    {
      name: "ui",
      testIgnore: /integration\.spec\.ts/,
      use: { baseURL: "http://localhost:4173" },
    },
    {
      name: "integration",
      testMatch: /integration\.spec\.ts/,
      // one shared server and DB, and logout revokes every session of the user
      workers: 1,
      use: { baseURL: "http://localhost:3997" },
    },
  ],
  webServer: [
    {
      command: "npx vite preview --port 4173 --strictPort",
      url: "http://localhost:4173/admin/",
      reuseExistingServer: !process.env.CI,
    },
    {
      command: "bash e2e/start-backend.sh 3997",
      url: "http://localhost:3997/admin/",
      reuseExistingServer: !process.env.CI,
      timeout: 180_000,
      // SIGTERM lets start-backend.sh delete its temp dir
      gracefulShutdown: { signal: "SIGTERM", timeout: 5000 },
    },
  ],
});
