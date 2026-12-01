import { test, expect, toast } from "./fixtures";
import { makeImage, UA } from "./mock-api";

test.describe("image details", () => {
  test("shows the image, its details and its views", async ({ page, loggedIn }) => {
    loggedIn.imageViews[1].push({ id: 99, image_id: 1, ip: "1.1.1.1", country_code: "UNKNOWN", country_name: "Unknown", user_agent: UA.curl, viewed_at: "not a date" });
    const release = loggedIn.hold("/api/stats/1");
    await page.goto("/admin/dashboard/images/1");
    await expect(page.locator(".animate-pulse").first()).toBeVisible();
    release();

    await expect(page.getByRole("heading", { name: "photo-1.png" })).toBeVisible();
    const details = page.locator("dl");
    await expect(details).toContainText("1.5 KB");
    await expect(details).toContainText("ago");
    await expect(details).toContainText("Public");
    await expect(page.getByRole("img", { name: "photo-1.png" })).toHaveClass(/opacity-100/);

    const table = page.locator("table");
    for (const browser of ["Chrome", "Firefox", "Safari", "Edge", "Internet Explorer", "Opera", "Unknown"]) {
      await expect(table.getByRole("cell", { name: browser, exact: true }).first()).toBeVisible();
    }
    await expect(table.getByText("Germany")).toBeVisible();
    await expect(table.getByRole("cell", { name: "Unknown", exact: true }).first()).toBeVisible();
    await expect(table.getByText("Invalid date")).toBeVisible();
    await expect(table.getByText("198.51.100.1", { exact: true })).toBeVisible();
  });

  test("an image with no views says so, and 0 bytes is formatted", async ({ page, loggedIn }) => {
    loggedIn.images = [makeImage(7, "png", { size: 0, isPrivate: true, privateKey: "k" })];
    await page.goto("/admin/dashboard/images/7");
    await expect(page.getByText("No views yet")).toBeVisible();
    await expect(page.locator("dl")).toContainText("0 Bytes");
    await expect(page.locator("dl")).toContainText("Private");
  });

  test("back button returns to the grid", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/1");
    await page.getByRole("button", { name: "Back to Images" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
  });

  test("copy link puts the share URL on the clipboard", async ({ page, context, loggedIn }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto("/admin/dashboard/images/3");
    await page.getByTitle("Copy Link").click();
    await expect(toast(page)).toContainText("Image link has been copied to clipboard");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("/img0000003.jpg?key=");
  });

  test("toggles privacy", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/1");
    await page.getByTitle("Make Private").click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Image is now private");
    await expect(page.locator("dl")).toContainText("Private");

    await page.getByTitle("Make Public").click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Public" }).click();
    await expect(toast(page)).toContainText("Image is now public");
    await expect(page.locator("dl")).toContainText("Public");
  });

  test("privacy errors are reported, with a session hint for CSRF", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/1");
    loggedIn.fail("/api/privacy", 500);
    await page.getByTitle("Make Private").click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Failed to update image privacy. Please try again.");

    loggedIn.failures.clear();
    await page.route("**/api/privacy/1", (r) =>
      r.fulfill({ status: 403, json: { success: false, error: "Invalid CSRF token" } })
    );
    loggedIn.fail("/api/refresh", 401);
    await page.getByTitle("Make Private").click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Session expired. Please refresh the page.");
  });

  test("deletes the image and returns to the grid", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/2");
    await page.getByTitle("Delete").click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
    await expect(toast(page)).toContainText("Image deleted successfully");
    expect(loggedIn.calls("DELETE", "/api/delete/2")).toHaveLength(1);
  });

  test("delete errors are reported, with a session hint for CSRF", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/2");
    loggedIn.fail("/api/delete", 500);
    await page.getByTitle("Delete").click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(toast(page)).toContainText("Failed to delete image. Please try again.");

    loggedIn.failures.clear();
    await page.route("**/api/delete/2", (r) =>
      r.fulfill({ status: 403, json: { success: false, error: "Invalid CSRF token" } })
    );
    loggedIn.fail("/api/refresh", 401);
    await page.getByTitle("Delete").click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(toast(page)).toContainText("Session expired. Please refresh the page.");
  });

  test("an unknown image shows not-found, then redirects to the grid", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/999");
    await expect(toast(page)).toContainText("Failed to load image details");
    await expect(page.getByText("Image not found")).toBeVisible();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/, { timeout: 5000 });
  });

  test("a non-numeric id is rejected the same way", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/abc");
    await expect(page.getByText("Image not found")).toBeVisible();
    await page.getByRole("button", { name: "Back to Images" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
    expect(loggedIn.calls("GET", "/api/stats/abc")).toHaveLength(0);
  });
});
