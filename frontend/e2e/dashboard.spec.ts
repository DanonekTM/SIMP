import { test, expect } from "./fixtures";

test.describe("dashboard", () => {
  test("shows skeletons while loading, then the stats", async ({ page, loggedIn }) => {
    const release = loggedIn.hold("/api/stats/dashboard");
    await page.goto("/admin/dashboard");
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
    await expect(page.locator(".animate-pulse").first()).toBeVisible();
    release();

    const card = (title: string) => page.locator("div.rounded-lg", { has: page.getByText(title, { exact: true }) }).first();
    await expect(card("Total Views")).toContainText("18,000");
    await expect(card("Images Hosted")).toContainText("3");
    await expect(card("Private Images")).toContainText("1");
    await expect(card("Disk Usage")).toContainText("25.0%");
    await expect(card("Disk Usage")).toContainText("256 MB of 1 GB");
  });

  test("nothing moves when the data arrives, however little there is", async ({ page, loggedIn }) => {
    loggedIn.recentViews = loggedIn.recentViews.slice(0, 1);
    loggedIn.countryViews = loggedIn.countryViews.slice(0, 1);
    const releaseStats = loggedIn.hold("/api/stats/dashboard");
    const releaseRecent = loggedIn.hold("/api/stats/recent-views");
    await page.goto("/admin/dashboard");
    await expect(page.locator(".animate-pulse").first()).toBeVisible();

    const section = (title: string) =>
      page.locator("div.rounded-lg", { has: page.getByText(title, { exact: true }) }).first();
    const boxes = async () => ({
      recent: await section("Recent Views").boundingBox(),
      countries: await section("Views by Country").boundingBox(),
    });
    const loading = await boxes();
    releaseStats();
    releaseRecent();
    await expect(page.getByText("No recent views")).toHaveCount(0);
    await expect(page.locator(".animate-pulse")).toHaveCount(0);
    const loaded = await boxes();

    for (const key of ["recent", "countries"] as const) {
      expect(loaded[key]!.y).toBeCloseTo(loading[key]!.y, 0);
      expect(loaded[key]!.height).toBeCloseTo(loading[key]!.height, 0);
    }
  });

  test("renders the views chart with a tooltip", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard");
    const chart = page.locator(".recharts-wrapper");
    await expect(chart).toBeVisible();
    await expect(page.locator(".recharts-line-curve")).toBeVisible();
    const box = (await chart.boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.6, box.y + box.height / 2);
    await expect(page.locator(".recharts-tooltip-wrapper")).toContainText(/Views/);
  });

  test("recent views table lists browsers, countries and links", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard");
    const table = page.locator("table").first();
    for (const browser of ["Chrome", "Firefox", "Safari", "Edge", "Internet Explorer", "Unknown"]) {
      await expect(table.getByRole("cell", { name: browser, exact: true }).first()).toBeVisible();
    }
    await expect(table.getByText("United States")).toBeVisible();
    await expect(table.getByRole("img", { name: "Checkered flag" }).first()).toBeVisible();
    await expect(table.getByText("203.0.113.1", { exact: true })).toBeVisible();
    await expect(table.getByText(/30\/11\/2026 \d\d:00:00/).first()).toBeVisible();

    await table.getByRole("link", { name: "img0000001" }).first().click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images\/1$/);
  });

  test("views by country shows bars and percentages", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard");
    const section = page.locator("div.rounded-lg", { has: page.getByText("Views by Country") });
    await expect(section.getByText("30 (75.0%)")).toBeVisible();
    await expect(section.getByRole("img", { name: "us flag" })).toBeVisible();
    await expect(section.getByText("Unknown")).toBeVisible();
  });

  test("empty data shows empty states", async ({ page, loggedIn }) => {
    loggedIn.viewsData = [];
    loggedIn.countryViews = [];
    loggedIn.recentViews = [];
    loggedIn.images = [];
    loggedIn.disk = { total: 0, used: 0, percentage: 0 };
    await page.goto("/admin/dashboard");
    await expect(page.getByText("No view data available")).toBeVisible();
    await expect(page.getByText("No country data available")).toBeVisible();
    await expect(page.getByText("No recent views")).toBeVisible();
    await expect(page.getByText("0 Bytes of 0 Bytes")).toBeVisible();
  });

  test("failed API calls fall back to zeros and show the table error", async ({ page, loggedIn }) => {
    for (const p of ["/api/stats/dashboard", "/api/stats/views", "/api/stats/disk-usage", "/api/stats/country-views", "/api/config"]) {
      loggedIn.fail(p, 500);
    }
    loggedIn.fail("/api/stats/recent-views", 500);
    await page.goto("/admin/dashboard");
    await expect(page.getByText("Error: Mock failure 500")).toBeVisible();
    await expect(page.getByText("No view data available")).toBeVisible();
    await expect(page.getByText("0.0%")).toBeVisible();
  });

  test("a non-JSON error falls back to the status text", async ({ page, loggedIn }) => {
    loggedIn.fail("/api/stats/recent-views", 502, false);
    await page.goto("/admin/dashboard");
    await expect(page.getByText("Error: Bad Gateway")).toBeVisible();
  });
});
