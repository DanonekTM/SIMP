import { test, expect, toast } from "./fixtures";
import { PASSWORD, USER } from "./mock-api";

test("works when the browser blocks localStorage", async ({ page, loggedIn }) => {
  // private-mode / blocked site data: every storage call throws
  await page.addInitScript(() => {
    Storage.prototype.getItem = () => {
      throw new Error("blocked");
    };
    Storage.prototype.setItem = () => {
      throw new Error("blocked");
    };
  });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/admin/dashboard/images");
  await expect(page.getByRole("img", { name: "photo-1.png" })).toBeVisible();
  await expect(page.locator("html")).toHaveClass(/dark/);
  await page.getByRole("button", { name: "Toggle theme" }).click();
  await expect(page.locator("html")).not.toHaveClass(/dark/);
});

test("cancelling the file dialog uploads nothing", async ({ page, loggedIn }) => {
  await page.goto("/admin/dashboard/images");
  await page.locator('input[type="file"]').setInputFiles([]);
  await expect(page.getByRole("button", { name: "Upload New" })).toBeEnabled();
  expect(loggedIn.calls("POST", "/api/upload")).toHaveLength(0);
});

test.describe("error messages", () => {
  const login = async (page: import("@playwright/test").Page) => {
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
  };

  test("a JSON error without a message shows the status", async ({ page }) => {
    await page.route("**/api/login", (r) => r.fulfill({ status: 500, json: {} }));
    await login(page);
    await expect(page.getByRole("alert")).toHaveText("HTTP error 500");
  });

  test("an error without status text (HTTP/2, e.g. via Cloudflare) shows the status", async ({ page }) => {
    // HTTP/2 has no reason phrase, so fetch's statusText is "" (route.fulfill can't produce that)
    await page.addInitScript(() => {
      const realFetch = window.fetch;
      window.fetch = (input, init) =>
        String(input).endsWith("/api/login")
          ? Promise.resolve(new Response("", { status: 502, statusText: "" }))
          : realFetch(input, init);
    });
    await login(page);
    await expect(page.getByRole("alert")).toHaveText("HTTP error 502");
  });
});

test("refresh works without a CSRF cookie", async ({ page, api }) => {
  api.authed = true; // a session whose csrf_token cookie expired
  await page.route("**/api/verify", (r) => r.fulfill({ json: {} }));
  await page.goto("/admin/dashboard");
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  expect(api.calls("POST", "/api/refresh").length).toBeGreaterThan(0);
});

test("the upload toast can be dismissed", async ({ page, loggedIn }) => {
  await page.goto("/admin/dashboard/images");
  await page.locator('input[type="file"]').setInputFiles({ name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("x") });
  await expect(toast(page)).toContainText("File type not allowed");
  await toast(page).getByRole("button").click();
  await expect(page.locator("li[data-state=open]")).toHaveCount(0);
});
