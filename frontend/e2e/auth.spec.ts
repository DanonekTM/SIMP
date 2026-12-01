import { test, expect, toast } from "./fixtures";
import { PASSWORD, USER } from "./mock-api";

test.describe("login page", () => {
  test("renders the form and toggles password visibility", async ({ page, api }) => {
    await page.goto("/admin/");
    await expect(page).toHaveTitle("Login | S.I.M.P");
    await expect(page.getByRole("heading", { name: "S.I.M.P" })).toBeVisible();
    await expect(page.getByText("Welcome back")).toBeVisible();

    const password = page.getByLabel("Password", { exact: true });
    await password.fill("hunter2");
    await expect(password).toHaveAttribute("type", "password");
    await page.getByRole("button", { name: "Show password" }).click();
    await expect(password).toHaveAttribute("type", "text");
    await page.getByRole("button", { name: "Hide password" }).click();
    await expect(password).toHaveAttribute("type", "password");
    expect(api.calls("GET", "/api/verify")).toHaveLength(0);
  });

  test("shows an error for wrong credentials", async ({ page, api }) => {
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill("wrong");
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toHaveText("Unauthorized");
    await expect(page).toHaveURL(/\/admin\/?$/);
    expect(api.authed).toBe(false);
  });

  test("shows the server's JSON error message", async ({ page, api }) => {
    api.fail("/api/login", 429);
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toHaveText("Mock failure 429");
  });

  test("logs in, greets and lands on the dashboard", async ({ page, api }) => {
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
    await expect(toast(page)).toContainText(`Successfully logged in as ${USER}`);
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
    expect(api.calls("POST", "/api/login")[0].body).toContain(USER);
  });

  test("rejects a login response without a username", async ({ page }) => {
    await page.route("**/api/login", (r) => r.fulfill({ json: {} }));
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toHaveText("Invalid response data from server");
  });

  test("rejects a non-JSON success response", async ({ page }) => {
    await page.route("**/api/login", (r) => r.fulfill({ body: "ok", contentType: "text/plain" }));
    await page.goto("/admin/");
    await page.getByLabel("Email").fill(USER);
    await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toHaveText("Invalid response format");
  });
});

test.describe("session", () => {
  test("protected pages redirect to login without a session", async ({ page, api }) => {
    await page.goto("/admin/dashboard");
    await expect(page).toHaveURL(/\/admin\/?$/);
    await expect(page.getByRole("button", { name: "Sign in" })).toBeVisible();
    expect(api.calls("GET", "/api/verify").length).toBeGreaterThan(0);
  });

  test("an existing session opens protected pages directly", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await expect(page.getByRole("heading", { name: "Images" })).toBeVisible();
    await expect(page).toHaveTitle("Images | S.I.M.P");
  });

  test("falls back to refresh when verify returns no username", async ({ page, loggedIn }) => {
    await page.route("**/api/verify", (r) => r.fulfill({ json: {} }));
    await page.goto("/admin/dashboard");
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
    expect(loggedIn.calls("POST", "/api/refresh").length).toBeGreaterThan(0);
  });

  test("logs out when verify and refresh both fail", async ({ page, loggedIn }) => {
    await page.route("**/api/verify", (r) => r.fulfill({ json: {} }));
    await page.route("**/api/refresh", (r) => r.fulfill({ json: { success: false } }));
    await page.goto("/admin/dashboard");
    await expect(page).toHaveURL(/\/admin\/?$/);
  });

  test("logs out when the refresh request errors", async ({ page, loggedIn }) => {
    await page.route("**/api/verify", (r) => r.fulfill({ json: {} }));
    loggedIn.fail("/api/refresh", 401, false);
    await page.goto("/admin/dashboard");
    await expect(page).toHaveURL(/\/admin\/?$/);
  });

  test("refreshes the session every 14 minutes", async ({ page, loggedIn }) => {
    await page.clock.install();
    await page.goto("/admin/dashboard");
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
    await page.clock.runFor(14 * 60 * 1000);
    await expect.poll(() => loggedIn.calls("POST", "/api/refresh").length).toBeGreaterThan(0);
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
  });

  test("a failed background refresh logs the user out", async ({ page, loggedIn }) => {
    await page.clock.install();
    await page.goto("/admin/dashboard");
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
    await page.route("**/api/refresh", (r) => r.fulfill({ json: { success: false } }));
    await page.clock.runFor(14 * 60 * 1000);
    await expect(page).toHaveURL(/\/admin\/?$/);
  });

  test("the logout button ends the session", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard");
    const logout = page.getByRole("button", { name: "Log out" });
    await expect(logout).toHaveAttribute("title", `Log out ${USER}`);
    await logout.click();
    await expect(page).toHaveURL(/\/admin\/?$/);
    await expect(toast(page)).toContainText("Successfully logged out");
    expect(loggedIn.calls("POST", "/api/logout")[0]).toBeTruthy();
  });

  test("logout still signs out locally when the API fails", async ({ page, loggedIn }) => {
    page.on("pageerror", () => {}); // the rejected logout promise is expected
    await page.goto("/admin/dashboard");
    loggedIn.fail("/api/logout", 500);
    await page.getByRole("button", { name: "Log out" }).click();
    await expect(page).toHaveURL(/\/admin\/?$/);
  });
});
