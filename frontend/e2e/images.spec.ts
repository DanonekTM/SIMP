import { test, expect, toast } from "./fixtures";
import { makeImage, PNG } from "./mock-api";
import type { Page } from "@playwright/test";

const card = (page: Page, filename: string) =>
  page.locator("div.rounded-lg.group", { has: page.getByRole("img", { name: filename }) });

const upload = (page: Page, name: string, mimeType: string, buffer: Buffer) =>
  page.locator('input[type="file"]').setInputFiles({ name, mimeType, buffer });

test.describe("image grid", () => {
  test("lists images with size, views and privacy badge", async ({ page, loggedIn }) => {
    loggedIn.images = [
      makeImage(1, "png", { views: 999, size: 512 }),
      makeImage(2, "gif", { views: 1500, size: 2048 }),
      makeImage(3, "jpg", { views: 2_500_000, size: 3 * 1024 * 1024, isPrivate: true, privateKey: "k" }),
    ];
    await page.goto("/admin/dashboard/images");
    await expect(page.getByRole("heading", { name: "Images" })).toBeVisible();

    await expect(card(page, "photo-1.png")).toContainText("999");
    await expect(card(page, "photo-2.gif")).toContainText("1.5K");
    await expect(card(page, "photo-3.jpg")).toContainText("2.5M");
    await expect(card(page, "photo-3.jpg").getByRole("button", { name: "Make Public" })).toBeVisible();
    await expect(card(page, "photo-1.png").getByRole("button", { name: "Make Private" })).toBeVisible();

    // hover overlay with filename, date and size
    await card(page, "photo-1.png").hover();
    await expect(card(page, "photo-1.png").getByText("512 B")).toBeVisible();
    await expect(card(page, "photo-2.gif").getByText("2.0 KB")).toBeAttached();
    await expect(card(page, "photo-3.jpg").getByText("3.0 MB")).toBeAttached();

    // images load through the authenticated proxy and fade in
    await expect(card(page, "photo-1.png").getByRole("img", { name: "photo-1.png" })).toHaveClass(/opacity-100/);
  });

  test("a broken image shows a placeholder instead of the picture", async ({ page, loggedIn }) => {
    loggedIn.images = [makeImage(1, "png", { uuid: "broken0001" })];
    await page.goto("/admin/dashboard/images");
    await expect(page.getByLabel("Image failed to load")).toBeVisible();
  });

  test("renders as many skeletons as the last visit had cards", async ({ page, loggedIn }) => {
    await page.addInitScript(() => localStorage.setItem("simp:lastImageCount", "2"));
    const release = loggedIn.hold("/api/list");
    await page.goto("/admin/dashboard/images");
    await expect(page.locator(".grid > div.rounded-lg")).toHaveCount(2);
    release();
    await expect(card(page, "photo-1.png")).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem("simp:lastImageCount"))).toBe("3");
  });

  test("copy link copies the public and the private URL", async ({ page, context, loggedIn }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto("/admin/dashboard/images");

    await card(page, "photo-1.png").getByRole("button", { name: "Copy Link" }).click();
    await expect(toast(page)).toContainText("Link copied!");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("http://localhost:4173/img0000001.png");

    await card(page, "photo-3.jpg").getByRole("button", { name: "Copy Link" }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      `http://localhost:4173/img0000003.jpg?key=${encodeURIComponent(btoa("s3cretKey"))}`
    );
  });

  test("clicking the preview opens the image details", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await card(page, "photo-2.gif").getByRole("link", { name: "Statistics for photo-2.gif" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images\/2$/);
  });

  test("open links to the shared URL in a new tab, with the key for private images", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    const open = card(page, "photo-3.jpg").getByRole("link", { name: "Open" });
    await expect(open).toHaveAttribute("href", `http://localhost:4173/img0000003.jpg?key=${encodeURIComponent(btoa("s3cretKey"))}`);
    await expect(open).toHaveAttribute("target", "_blank");
    await expect(open).toHaveAttribute("rel", "noopener noreferrer");
  });

  test("shows an error with a working retry", async ({ page, loggedIn }) => {
    loggedIn.fail("/api/list", 500);
    await page.goto("/admin/dashboard/images");
    // React Query retries 3 times with backoff before giving up
    await expect(page.getByText("Mock failure 500")).toBeVisible({ timeout: 15_000 });
    loggedIn.failures.clear();
    await page.getByRole("button", { name: "Try again" }).click();
    await expect(card(page, "photo-1.png")).toBeVisible();
  });

  test("empty library shows the empty state", async ({ page, loggedIn }) => {
    loggedIn.images = [];
    await page.goto("/admin/dashboard/images");
    await expect(page.getByText("No images found")).toBeVisible();
  });
});

test("videos show as a muted first frame with a play badge and can be filtered", async ({ page, loggedIn }) => {
  loggedIn.images.push(makeImage(4, "mp4"), makeImage(5, "psd"));
  await page.goto("/admin/dashboard/images");
  const video = page.locator("video[aria-label='photo-4.mp4']");
  await expect(video).toHaveAttribute("src", "/api/proxy/img0000004.mp4");
  expect(await video.evaluate((v: HTMLVideoElement) => v.muted && !v.controls)).toBe(true);
  // files aren't listed among images and videos
  await expect(page.getByRole("img", { name: "photo-5.psd" })).toHaveCount(0);

  await page.getByRole("combobox").click();
  await page.getByRole("option", { name: "Videos" }).click();
  await expect(video).toBeVisible();
  await expect(page.getByRole("img", { name: "photo-1.png" })).toHaveCount(0);
  expect(loggedIn.calls("GET", "/api/list").at(-1)?.search).toBe("?type=video");
});

test.describe("filters", () => {
  test("type filter, empty result and clear", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await expect(card(page, "photo-1.png")).toBeVisible();

    await page.getByRole("combobox").click();
    await page.getByRole("option", { name: "GIFs" }).click();
    await expect(card(page, "photo-2.gif")).toBeVisible();
    await expect(card(page, "photo-1.png")).toHaveCount(0);
    expect(loggedIn.calls("GET", "/api/list").some((r) => r.search === "?type=gif")).toBe(true);

    await page.getByRole("combobox").click();
    await page.getByRole("option", { name: "Images" }).click();
    await expect(card(page, "photo-1.png")).toBeVisible();
    await expect(card(page, "photo-2.gif")).toHaveCount(0);

    loggedIn.images = loggedIn.images.filter((i) => i.extension === "gif");
    await page.getByRole("combobox").click();
    await page.getByRole("option", { name: "All" }).click();
    await page.getByRole("combobox").click();
    await page.getByRole("option", { name: "Images" }).click();
    await expect(page.getByText("No images match your filters")).toBeVisible();

    await page.getByTitle("Clear filters").click();
    await expect(card(page, "photo-2.gif")).toBeVisible();
    await expect(page.getByTitle("Clear filters")).toHaveCount(0);
  });

  test("date range picker filters by upload date", async ({ page, loggedIn }) => {
    await page.clock.setFixedTime(new Date("2026-11-20T12:00:00"));
    await page.goto("/admin/dashboard/images");
    await expect(card(page, "photo-1.png")).toBeVisible();

    await page.getByRole("button", { name: "Pick a date range" }).click();
    const cal = page.getByRole("dialog");
    await cal.getByRole("button", { name: /November 12th, 2026/ }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: /^Nov 12, 2026/ })).toBeVisible();
    await expect.poll(() => loggedIn.calls("GET", "/api/list").at(-1)?.search).toContain("from=2026-11-12");

    await page.getByRole("button", { name: /^Nov 12, 2026/ }).click();
    await cal.getByRole("button", { name: /November 13th, 2026/ }).click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: "Nov 12, 2026 - Nov 13, 2026" })).toBeVisible();
    await expect.poll(() => loggedIn.calls("GET", "/api/list").at(-1)?.search).toContain("to=2026-11-13");
    await expect(card(page, "photo-2.gif")).toBeVisible();
    await expect(card(page, "photo-1.png")).toHaveCount(0);

    await page.getByTitle("Clear filters").click();
    await expect(page.getByRole("button", { name: "Pick a date range" })).toBeVisible();
  });
});

test.describe("upload", () => {
  test("uploads a valid image and shows it", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await expect(card(page, "photo-1.png")).toBeVisible();
    const release = loggedIn.hold("/api/upload");
    await upload(page, "new-shot.png", "image/png", PNG);
    await expect(page.getByRole("button", { name: "Uploading..." })).toBeDisabled();
    release();
    await expect(toast(page)).toContainText("Uploaded successfully!");
    await expect(card(page, "new-shot.png")).toBeVisible();
  });

  test("shows the uploading empty state on an empty library", async ({ page, loggedIn }) => {
    loggedIn.images = [];
    await page.goto("/admin/dashboard/images");
    await expect(page.getByText("No images found")).toBeVisible();
    const release = loggedIn.hold("/api/upload");
    await upload(page, "first.png", "image/png", PNG);
    await expect(page.getByText("Uploading your image...")).toBeVisible();
    release();
    await expect(card(page, "first.png")).toBeVisible();
  });

  test("only offers and accepts the configured extensions", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    // explicit extensions, so the OS picker no longer offers .jfif/.pjpeg/.pjp for "image/jpeg"
    await expect(page.locator('input[type="file"]')).toHaveAttribute(
      "accept",
      ".jpg,.jpeg,.png,.gif,.webp,.bmp,.svg,.mp4,.webm,.tiff,.psd,.xcf,.blend"
    );
    await upload(page, "notes.txt", "text/plain", Buffer.from("hi"));
    await expect(toast(page)).toContainText("File type not allowed");
    await expect(toast(page)).toContainText("Allowed: .jpg, .jpeg, .png");
    await upload(page, "no-extension", "application/octet-stream", Buffer.from("hi"));
    await expect(toast(page)).toContainText("File type not allowed");
    expect(loggedIn.calls("POST", "/api/upload")).toHaveLength(0);
  });

  test("a file uploaded from Images points to the Files page", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await upload(page, "layers.psd", "image/vnd.adobe.photoshop", Buffer.from("8BPS"));
    await expect(toast(page)).toContainText("You'll find it under Files.");
    await expect(page.getByText("layers.psd")).toHaveCount(0);
  });

  test("custom types are accepted even without a known MIME type", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/files");
    await upload(page, "scene.BLEND", "", Buffer.from("BLENDER"));
    await expect(toast(page)).toContainText("Uploaded successfully!");
    await expect(page.getByRole("listitem").filter({ hasText: "scene.BLEND" })).toContainText("blend");
  });

  test("rejects files over the configured size", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await expect.poll(() => loggedIn.calls("GET", "/api/config").length).toBeGreaterThan(0);
    await upload(page, "huge.png", "image/png", Buffer.alloc(1024 * 1024 + 1));
    await expect(toast(page)).toContainText("Please upload a file smaller than 1MB.");
  });

  test("an unparsable size limit falls back to 1MB", async ({ page, loggedIn }) => {
    loggedIn.config.max_file_size = "lots";
    await page.goto("/admin/dashboard/images");
    await expect.poll(() => loggedIn.calls("GET", "/api/config").length).toBeGreaterThan(0);
    await upload(page, "huge.png", "image/png", Buffer.alloc(1024 * 1024 + 1));
    await expect(toast(page)).toContainText("smaller than lots");
  });

  test("still works when the config request fails", async ({ page, loggedIn }) => {
    loggedIn.fail("/api/config", 500);
    await page.goto("/admin/dashboard/images");
    await upload(page, "ok.png", "image/png", PNG);
    await expect(toast(page)).toContainText("Uploaded successfully!");
  });

  test("shows the server error when the upload fails", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    loggedIn.fail("/api/upload", 400);
    await upload(page, "bad.png", "image/png", PNG);
    await expect(toast(page)).toContainText("Mock failure 400");
  });
});

test.describe("privacy and delete", () => {
  test("makes an image private, then public again", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    const c = card(page, "photo-1.png");

    await c.getByRole("button", { name: "Make Private" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Only the private link");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);

    await c.getByRole("button", { name: "Make Private" }).click();
    await dialog.getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Image is now private");
    expect(JSON.parse(loggedIn.calls("POST", "/api/privacy/1")[0].body!)).toEqual({ isPrivate: true });
    await expect(c.getByRole("button", { name: "Make Public" })).toBeVisible();

    await c.getByRole("button", { name: "Make Public" }).click();
    await expect(dialog).toContainText("Anyone with the image URL");
    await dialog.getByRole("button", { name: "Make Public" }).click();
    await expect(toast(page)).toContainText("Image is now public");
  });

  test("shows an error when the privacy change fails", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    loggedIn.fail("/api/privacy", 500);
    await card(page, "photo-1.png").getByRole("button", { name: "Make Private" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Mock failure 500");
  });

  test("retries once after refreshing an expired CSRF token", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    let first = true;
    await page.route("**/api/privacy/1", (r) => {
      if (!first) return r.fallback();
      first = false;
      return r.fulfill({ status: 403, json: { success: false, error: "Invalid CSRF token" } });
    });
    await card(page, "photo-1.png").getByRole("button", { name: "Make Private" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Image is now private");
    expect(loggedIn.calls("POST", "/api/refresh").length).toBeGreaterThan(0);
  });

  test("surfaces the CSRF error when the refresh fails too", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    await page.route("**/api/privacy/1", (r) =>
      r.fulfill({ status: 403, json: { success: false, error: "Invalid CSRF token" } })
    );
    loggedIn.fail("/api/refresh", 401);
    await card(page, "photo-1.png").getByRole("button", { name: "Make Private" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Invalid CSRF token");
  });

  test("deletes an image after confirmation", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    const c = card(page, "photo-2.gif");

    await c.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
    await expect(c).toBeVisible();

    await c.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(toast(page)).toContainText("Image deleted successfully");
    await expect(c).toHaveCount(0);
    expect(loggedIn.calls("DELETE", "/api/delete/2")).toHaveLength(1);
  });

  test("shows an error when delete fails", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images");
    loggedIn.fail("/api/delete", 500);
    await card(page, "photo-2.gif").getByRole("button", { name: "Delete" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(toast(page)).toContainText("Mock failure 500");
    await expect(card(page, "photo-2.gif")).toBeVisible();
  });
});
