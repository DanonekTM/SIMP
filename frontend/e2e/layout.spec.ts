import { test, expect, toast } from "./fixtures";

test.describe("navbar", () => {
  test("desktop links switch pages and mark the active one", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard");
    const nav = page.locator("header nav");
    await expect(nav.locator("[aria-current=page]")).toHaveText("Dashboard");

    await nav.getByRole("link", { name: "Images" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
    await expect(nav.locator("[aria-current=page]")).toHaveText("Images");

    await nav.getByRole("link", { name: "Dashboard" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
  });

  test("the logo goes to the dashboard, and is a no-op when already there", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await page.getByRole("link", { name: "S.I.M.P" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
    await page.getByRole("link", { name: "S.I.M.P" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
  });

  test("theme toggle switches and persists the theme", async ({ page, loggedIn }) => {
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto("/admin/dashboard");
    const html = page.locator("html");
    await expect(html).toHaveClass(/dark/);

    await page.getByRole("button", { name: "Toggle theme" }).click();
    await expect(html).not.toHaveClass(/dark/);
    expect(await page.evaluate(() => localStorage.getItem("theme"))).toBe("light");

    await page.reload();
    await expect(html).not.toHaveClass(/dark/);
    await page.getByRole("button", { name: "Toggle theme" }).click();
    await expect(html).toHaveClass(/dark/);
  });

  test("follows the system theme when nothing is saved", async ({ page, loggedIn }) => {
    await page.emulateMedia({ colorScheme: "light" });
    await page.goto("/admin/dashboard");
    await expect(page.locator("html")).not.toHaveClass(/dark/);
  });

  test("mobile menu opens, navigates and closes", async ({ page, loggedIn }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await page.goto("/admin/dashboard");
    const menu = page.getByRole("heading", { name: "Navigation" }).locator("../..");

    await page.getByRole("button", { name: "Open menu" }).click();
    await expect(page.locator("body")).toHaveCSS("overflow", "hidden");
    await expect(menu.locator("[aria-current=page]")).toHaveText("Dashboard");
    await menu.getByRole("link", { name: "Images" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
    await expect(page.locator("body")).toHaveCSS("overflow", "auto");

    await page.getByRole("button", { name: "Open menu" }).click();
    await page.getByRole("button", { name: "Close menu" }).click();
    await expect(page.locator("body")).toHaveCSS("overflow", "auto");

    await page.getByRole("button", { name: "Open menu" }).click();
    await page.locator("div.fixed.inset-0").click({ position: { x: 10, y: 400 } });
    await expect(page.locator("body")).toHaveCSS("overflow", "auto");

    await page.getByRole("button", { name: "Open menu" }).click();
    await menu.getByRole("link", { name: "Dashboard" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
  });
});

test("footer shows version info", async ({ page, loggedIn }) => {
  await page.goto("/admin/dashboard");
  await expect(page.getByText(`S.I.M.P © ${new Date().getFullYear()}`)).toBeVisible();
  await page.getByTitle("View version info").click();
  // injected at build time from VITE_APP_VERSION (the release workflows pass the release version)
  await expect(toast(page)).toContainText("Running version: e2e-build");
  await expect(toast(page).getByRole("link", { name: /github\.com\/DanonekTM\/SIMP/ })).toHaveAttribute(
    "target",
    "_blank"
  );
  // toast close button
  await toast(page).getByRole("button").click();
  await expect(page.locator("li[data-state=open]")).toHaveCount(0);
});

test.describe("routing", () => {
  test("unknown pages show the 404 screen", async ({ page, loggedIn }) => {
    await page.goto("/admin/does/not/exist");
    await expect(page.getByRole("heading", { name: "404" })).toBeVisible();
    await expect(page).toHaveTitle("Page Not Found | S.I.M.P");
    await page.getByRole("button", { name: "Back to Dashboard" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard$/);
  });

  test("/images redirects to the images page", async ({ page, loggedIn }) => {
    await page.goto("/admin/images");
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
  });

  test("/images/:id redirects to that image", async ({ page, loggedIn }) => {
    await page.goto("/admin/images/1");
    await expect(page).toHaveURL(/\/admin\/dashboard\/images\/1$/);
    await expect(page).toHaveTitle("Image Details | S.I.M.P");
  });

  test("the redirect routes require a session", async ({ page, api }) => {
    await page.goto("/admin/images");
    await expect(page).toHaveURL(/\/admin\/?$/);
  });
});
