import { test as base, expect, type Page } from "@playwright/test";
import { mkdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { randomUUID } from "node:crypto";
import { MockApi } from "./mock-api";

const NYC_DIR = resolve(import.meta.dirname, "../.nyc_output");

// The instrumented build (npm run build:coverage) keeps counters in window.__coverage__.
// A full navigation throws them away, so they are saved before every goto/reload and at test end.
async function saveCoverage(page: Page) {
  if (page.isClosed()) return;
  const cov = await page.evaluate(() => (window as unknown as { __coverage__?: object }).__coverage__).catch(() => undefined);
  if (!cov) return;
  mkdirSync(NYC_DIR, { recursive: true });
  writeFileSync(join(NYC_DIR, `${randomUUID()}.json`), JSON.stringify(cov));
}

export const test = base.extend<{ api: MockApi; loggedIn: MockApi }>({
  page: async ({ page }, use) => {
    const goto = page.goto.bind(page);
    const reload = page.reload.bind(page);
    page.goto = async (...args) => {
      await saveCoverage(page);
      return goto(...args);
    };
    page.reload = async (...args) => {
      await saveCoverage(page);
      return reload(...args);
    };
    await use(page);
    await saveCoverage(page);
  },
  api: async ({ page }, use) => {
    const api = new MockApi(page);
    await api.install();
    await use(api);
  },
  // An authenticated session, without going through the login form
  loggedIn: async ({ api }, use) => {
    await api.login();
    await use(api);
  },
});

export { expect };

/** Toast region rendered by components/ui/toaster.tsx */
export const toast = (page: Page) => page.locator("ol li[data-state=open]").last();
