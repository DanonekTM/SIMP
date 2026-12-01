import { test, expect, toast } from "./fixtures";
import { makeImage } from "./mock-api";
import type { Page } from "@playwright/test";

const row = (page: Page, filename: string) =>
  page.getByRole("list", { name: "Files" }).getByRole("listitem").filter({ hasText: filename });

test.describe("files page", () => {
  test.beforeEach(({ loggedIn }) => {
    loggedIn.images.push(
      makeImage(4, "psd"),
      makeImage(5, "tiff", { isPrivate: true, privateKey: "k" }),
      makeImage(6, "mp4")
    );
  });

  test("lists only download-only files, as rows", async ({ page, loggedIn }) => {
    const release = loggedIn.hold("/api/list");
    await page.goto("/admin/dashboard");
    await page.locator("header nav").getByRole("link", { name: "Files" }).click();
    await expect(page.getByRole("list", { name: "Loading files" }).getByRole("listitem")).not.toHaveCount(0);
    release();

    await expect(page).toHaveURL(/\/admin\/dashboard\/files$/);
    await expect(page).toHaveTitle("Files | S.I.M.P");
    await expect(page.getByRole("heading", { name: "Files" })).toBeVisible();

    await expect(page.getByRole("list", { name: "Files" }).getByRole("listitem")).toHaveCount(2);
    await expect(row(page, "photo-4.psd")).toContainText("psd");
    await expect(row(page, "photo-4.psd")).toContainText("6.0 KB");
    await expect(row(page, "photo-4.psd")).toContainText("12");
    await expect(row(page, "photo-4.psd").getByLabel("Private", { exact: true })).toHaveCount(0);
    await expect(row(page, "photo-5.tiff").getByLabel("Private", { exact: true })).toBeVisible();
    await expect(page.getByText("photo-1.png")).toHaveCount(0);
    await expect(page.locator("video")).toHaveCount(0);
    // no image-type filter on this page
    await expect(page.getByRole("combobox")).toHaveCount(0);
    expect(loggedIn.calls("GET", "/api/list")[0].search).toBe("?type=file");
    expect(await page.evaluate(() => localStorage.getItem("simp:lastFileCount"))).toBe("2");
  });

  test("copy link and open both use the /file/ download URL", async ({ page, context, loggedIn }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto("/admin/dashboard/files");
    await row(page, "photo-4.psd").getByRole("button", { name: "Copy Link" }).click();
    await expect(toast(page)).toContainText("Link copied!");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("http://localhost:4173/file/img0000004.psd");

    const open = row(page, "photo-4.psd").getByRole("link", { name: "Open" });
    await expect(open).toHaveAttribute("href", "http://localhost:4173/file/img0000004.psd");
    await expect(open).toHaveAttribute("target", "_blank");
  });

  test("privacy can be toggled from a row", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/files");
    await row(page, "photo-4.psd").getByRole("button", { name: "Make Private" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
    await expect(toast(page)).toContainText("Image is now private");
    await expect(row(page, "photo-4.psd").getByLabel("Private", { exact: true })).toBeVisible();
  });

  test("the file name opens the details, which offer a download and lead back to Files", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/files");
    await row(page, "photo-4.psd").getByRole("link", { name: "photo-4.psd" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/images\/4$/);
    await expect(page.getByTitle("Download")).toHaveAttribute("href", "/api/proxy/img0000004.psd");
    await expect(page.getByTitle("Download")).toHaveAttribute("download", "photo-4.psd");

    await page.getByRole("button", { name: "Back to Files" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/files$/);

    await row(page, "photo-5.tiff").getByRole("button", { name: "Delete" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(row(page, "photo-5.tiff")).toHaveCount(0);

    await page.goto("/admin/dashboard/images/4");
    await page.getByTitle("Delete").click();
    await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
    await expect(page).toHaveURL(/\/admin\/dashboard\/files$/);
  });

  test("empty state and uploading an image from Files", async ({ page, loggedIn }) => {
    loggedIn.images = [];
    await page.goto("/admin/dashboard/files");
    await expect(page.getByText("No files found")).toBeVisible();
    await page.locator('input[type="file"]').setInputFiles({ name: "pic.png", mimeType: "image/png", buffer: Buffer.from("x") });
    await expect(toast(page)).toContainText("You'll find it under Images.");
  });

  test("a video plays with controls on its details page", async ({ page, loggedIn }) => {
    await page.goto("/admin/dashboard/images/6");
    const video = page.locator("video[aria-label='photo-6.mp4']");
    expect(await video.evaluate((v: HTMLVideoElement) => v.controls && !v.muted)).toBe(true);
    await expect(page.getByRole("button", { name: "Back to Images" })).toBeVisible();
  });
});
