import { test, expect, toast } from "./fixtures";
import { PNG } from "./mock-api";

// Runs against the real Go server started by e2e/start-backend.sh (fresh DB each run).
// Credentials match the sed replacements in that script.
const USER = "e2e@example.com";
const PASSWORD = "e2e-password";
const UPLOAD_KEY = "e2e-upload-key";

// both tests share one server and database, so run them one after the other
test.describe.configure({ mode: "serial" });

test("login, upload, privacy, public link and delete against the real backend", async ({ page, request }) => {
  // unique per run: locally Playwright may reuse a server that still has earlier uploads
  const NAME = `integration-${Date.now()}.png`;
  // ShareX-style upload with the upload key, like a real client would do
  const res = await request.post("/api/upload", {
    multipart: { key: UPLOAD_KEY, file: { name: NAME, mimeType: "image/png", buffer: PNG } },
  });
  expect(res.ok()).toBe(true);
  const uploaded = await res.json();
  expect((await request.get(uploaded.url)).headers()["content-type"]).toBe("image/png");

  await page.goto("/admin/");
  await page.getByLabel("Email").fill(USER);
  await page.getByLabel("Password", { exact: true }).fill("wrong");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toBeVisible();

  await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();

  await page.locator("header nav").getByRole("link", { name: "Images" }).click();
  const card = page.locator("div.rounded-lg.group", { has: page.getByRole("img", { name: NAME }) });
  await expect(card.getByRole("img")).toHaveClass(/opacity-100/); // loaded through /api/proxy with the session cookie

  await card.getByRole("button", { name: "Make Private" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Make Private" }).click();
  await expect(toast(page)).toContainText("Image is now private");

  // the plain URL no longer serves the image; the private link (with key) does
  const list = await (await page.request.get("/api/list")).json();
  const img = list.images.find((i: { uuid: string }) => i.uuid === uploaded.uuid);
  expect(img.url).toContain("?key=");
  expect((await request.get(uploaded.url)).headers()["content-type"]).toContain("text/html");
  expect((await request.get(img.url)).headers()["content-type"]).toBe("image/png");

  await card.getByRole("link", { name: `Statistics for ${NAME}` }).click();
  await expect(page).toHaveURL(/\/admin\/dashboard\/images\/\d+$/);
  await expect(page.getByRole("heading", { level: 1, name: NAME })).toBeVisible();
  await page.getByTitle("Delete").click();
  await page.getByRole("dialog").getByRole("button", { name: "Delete" }).click();
  await expect(page).toHaveURL(/\/admin\/dashboard\/images$/);
  await expect(card).toHaveCount(0);

  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.getByRole("button", { name: "Sign in" })).toBeVisible();
});

test("videos play inline, files are downloads, SVGs are sandboxed (real backend)", async ({ page, request }) => {
  const run = Date.now(); // unique names, as above
  const up = async (name: string, mimeType: string, buffer: Buffer) => {
    const res = await request.post("/api/upload", {
      multipart: { key: UPLOAD_KEY, file: { name, mimeType, buffer } },
    });
    expect(res.ok(), await res.text()).toBe(true);
    return res.json();
  };

  const psd = await up(`layers-${run}.psd`, "image/vnd.adobe.photoshop", Buffer.concat([Buffer.from("8BPS"), Buffer.alloc(40)]));
  expect(psd.kind).toBe("file");
  expect(psd.url).toMatch(/^\/file\//);
  const download = await request.get(psd.url);
  expect(download.headers()["content-disposition"]).toContain(`attachment; filename=layers-${run}.psd`);
  const inline = await request.get(psd.url.replace("/file", ""), { maxRedirects: 0 });
  expect(inline.status()).toBe(301);
  expect(inline.headers()["location"]).toBe(psd.url);

  const svg = await up(`x-${run}.svg`, "image/svg+xml", Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>'));
  expect((await request.get(svg.url)).headers()["content-security-policy"]).toContain("sandbox");

  const mp4 = await up(`clip-${run}.mp4`, "video/mp4", Buffer.concat([Buffer.from("\x00\x00\x00\x18ftypisom", "latin1"), Buffer.alloc(40)]));
  expect(mp4.kind).toBe("video");

  // a renamed HTML file is refused for a built-in type
  const fake = await request.post("/api/upload", {
    multipart: { key: UPLOAD_KEY, file: { name: "evil.png", mimeType: "image/png", buffer: Buffer.from("<html><script>x</script></html>") } },
  });
  expect(fake.status()).toBe(400);

  await page.goto("/admin/");
  await page.getByLabel("Email").fill(USER);
  await page.getByLabel("Password", { exact: true }).fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.locator("header nav").getByRole("link", { name: "Files" }).click();
  await expect(page.getByRole("list", { name: "Files" }).getByRole("link", { name: `layers-${run}.psd` })).toBeVisible();
  await page.locator("header nav").getByRole("link", { name: "Images" }).click();
  await expect(page.locator(`video[aria-label='clip-${run}.mp4']`)).toBeVisible();
});
