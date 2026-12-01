import type { Page, Route } from "@playwright/test";

// In-memory stand-in for the Go API. Response shapes mirror backend/internal/handlers
// (ListImages, TogglePrivacy, GetImageStats, ...) so the UI is tested against the real contract;
// the "integration" project covers the real server end to end.

export const USER = "admin@example.com";
export const PASSWORD = "correct-horse";

// 1x1 PNG
export const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64"
);

export interface MockImage {
  id: number;
  uuid: string;
  filename: string;
  extension: string;
  size: number;
  uploadedAt: string;
  isPrivate: boolean;
  privateKey?: string;
  views: number;
  kind: "image" | "video" | "file";
  url: string;
}

// mirrors backend/internal/filetypes: unknown extensions are download-only files
const VIDEO = ["mp4", "webm"];
const IMAGE = ["jpg", "jpeg", "png", "gif", "webp", "bmp", "svg"];
export const kindOf = (ext: string): MockImage["kind"] =>
  IMAGE.includes(ext) ? "image" : VIDEO.includes(ext) ? "video" : "file";

const urlFor = (img: Omit<MockImage, "url">) => {
  const path = `${img.kind === "file" ? "/file" : ""}/${img.uuid}.${img.extension}`;
  return img.isPrivate && img.privateKey
    ? `${path}?key=${encodeURIComponent(btoa(img.privateKey))}`
    : path;
};

export const makeImage = (
  id: number,
  extension: string,
  extra: Partial<MockImage> = {}
): MockImage => {
  const base = {
    id,
    uuid: `img${String(id).padStart(7, "0")}`,
    filename: `photo-${id}.${extension}`,
    extension,
    size: 1536 * id,
    uploadedAt: `2026-11-${String(10 + id).padStart(2, "0")}T12:00:00`,
    isPrivate: false,
    views: id * 3,
    kind: kindOf(extension),
    ...extra,
  };
  return { ...base, url: urlFor(base) };
};

export const UA = {
  chrome:
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36",
  firefox: "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0",
  safari:
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15",
  edge: "Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0",
  ie: "Mozilla/5.0 (Windows NT 10.0; Trident/7.0; rv:11.0) like Gecko",
  opera: "Opera/9.80 (Windows NT 6.1) Presto/2.12 Version/12.16",
  curl: "curl/8.0",
};

type Failure = { status: number; json?: boolean };

export class MockApi {
  authed = false;
  images: MockImage[] = [
    makeImage(1, "png"),
    makeImage(2, "gif"),
    makeImage(3, "jpg", { isPrivate: true, privateKey: "s3cretKey" }),
  ];
  nextId = 100;
  config = {
    enable_ip_tracking: true,
    max_file_size: "1MB",
    allowed_extensions: ["jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "mp4", "webm", "tiff", "psd", "xcf", "blend"],
  };
  disk = { total: 1, used: 0.25, percentage: 25 };
  viewsData = Array.from({ length: 30 }, (_, i) => ({
    date: `2026-11-${String(i + 1).padStart(2, "0")}`,
    views: (i * 7) % 11,
  }));
  countryViews = [
    { country: "United States", code: "us", views: 30, percentage: 75 },
    { country: "Unknown", code: "unknown", views: 10, percentage: 25 },
  ];
  recentViews = Object.entries(UA).map(([name, ua], i) => ({
    id: i + 1,
    imageId: 1,
    imageUuid: "img0000001",
    ip: `203.0.113.${i + 1}`,
    country: i === 0 ? "United States" : "",
    country_name: i === 0 ? "United States" : "Unknown",
    country_code: i === 0 ? "US" : "UNKNOWN",
    userAgent: ua,
    viewedAt: "2026-11-30T10:00:00Z",
    _name: name,
  }));
  imageViews: Record<number, unknown[]> = {
    1: Object.values(UA).map((ua, i) => ({
      id: i + 1,
      image_id: 1,
      ip: `198.51.100.${i + 1}`,
      country_name: i === 0 ? "Germany" : "Unknown",
      country_code: i === 0 ? "DE" : "UNKNOWN",
      user_agent: ua,
      viewed_at: "2026-11-30T10:00:00Z",
    })),
  };
  failures = new Map<string, Failure>();
  delays = new Map<string, Promise<void>>();
  requests: { method: string; path: string; search: string; body?: string }[] = [];

  constructor(private page: Page) {}

  /** Make every request whose path starts with `prefix` fail. */
  fail(prefix: string, status = 500, json = true) {
    this.failures.set(prefix, { status, json });
  }

  /** Hold requests to `prefix` until the returned function is called. */
  hold(prefix: string) {
    let release!: () => void;
    this.delays.set(prefix, new Promise<void>((r) => (release = r)));
    return () => {
      this.delays.delete(prefix);
      release();
    };
  }

  calls(method: string, path: string) {
    return this.requests.filter((r) => r.method === method && r.path.startsWith(path));
  }

  async login() {
    this.authed = true;
    await this.setCsrfCookie();
  }

  private async setCsrfCookie() {
    await this.page.context().addCookies([
      { name: "csrf_token", value: "csrf-test-token", url: "http://localhost:4173" },
    ]);
  }

  async install() {
    await this.page.route("**/api/**", (route) => this.handle(route));
  }

  private json(route: Route, body: unknown, status = 200) {
    return route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
  }

  // Go's http.Error replies with text/plain
  private text(route: Route, body: string, status: number) {
    return route.fulfill({ status, contentType: "text/plain; charset=utf-8", body });
  }

  private async handle(route: Route) {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;
    const method = req.method();
    this.requests.push({ method, path, search: url.search, body: req.postData() ?? undefined });

    for (const [prefix, wait] of this.delays) if (path.startsWith(prefix)) await wait;
    for (const [prefix, f] of this.failures) {
      if (path.startsWith(prefix)) {
        return f.json
          ? this.json(route, { error: `Mock failure ${f.status}` }, f.status)
          : this.text(route, "boom", f.status);
      }
    }

    const publicPaths = ["/api/login", "/api/verify", "/api/refresh", "/api/upload"];
    if (!this.authed && !publicPaths.includes(path)) {
      return this.json(route, { success: false, error: "No access token found" }, 401);
    }

    if (path === "/api/login" && method === "POST") {
      const { username, password } = req.postDataJSON();
      if (username !== USER || password !== PASSWORD) return this.text(route, "Invalid credentials", 401);
      await this.login();
      return this.json(route, { username });
    }
    if (path === "/api/verify") {
      return this.authed ? this.json(route, { username: USER }) : this.text(route, "No access token found", 401);
    }
    if (path === "/api/refresh") {
      return this.authed
        ? this.json(route, { success: true, username: USER })
        : this.text(route, "No refresh token provided", 401);
    }
    if (path === "/api/logout") {
      this.authed = false;
      return this.json(route, { message: "Logged out successfully" });
    }
    if (path === "/api/config") return this.json(route, this.config);

    if (path === "/api/list") {
      const type = url.searchParams.get("type");
      const from = url.searchParams.get("from");
      const to = url.searchParams.get("to");
      const byType: Record<string, (i: MockImage) => boolean> = {
        media: (i) => i.kind !== "file",
        file: (i) => i.kind === "file",
        image: (i) => i.kind === "image" && i.extension !== "gif",
        gif: (i) => i.extension === "gif",
        video: (i) => i.kind === "video",
      };
      const images = this.images.filter(
        (i) =>
          (!type || byType[type](i)) &&
          (!from || i.uploadedAt >= from) &&
          (!to || i.uploadedAt.slice(0, 10) <= to)
      );
      return this.json(route, { images });
    }

    if (path === "/api/upload" && method === "POST") {
      const raw = req.postDataBuffer()?.toString("latin1") ?? "";
      const filename = /filename="([^"]+)"/.exec(raw)?.[1] ?? "upload.png";
      const ext = filename.split(".").pop()!.toLowerCase();
      const img = makeImage(this.nextId++, ext, { filename, views: 0, uploadedAt: "2026-12-01T09:00:00" });
      this.images.unshift(img);
      return this.json(route, img);
    }

    const del = /^\/api\/delete\/(\d+)$/.exec(path);
    if (del && method === "DELETE") {
      const id = Number(del[1]);
      this.images = this.images.filter((i) => i.id !== id);
      return this.json(route, { success: true, message: "Image deleted successfully" });
    }

    const priv = /^\/api\/privacy\/(\d+)$/.exec(path);
    if (priv && method === "POST") {
      const img = this.images.find((i) => i.id === Number(priv[1]));
      if (!img) return this.text(route, "Image not found", 404);
      const { isPrivate } = req.postDataJSON();
      img.isPrivate = isPrivate;
      img.privateKey = isPrivate ? "newRandomKey" : "";
      img.url = urlFor(img);
      return this.json(route, img);
    }

    if (path === "/api/stats/dashboard") {
      return this.json(route, {
        total_images: this.images.length,
        private_images: this.images.filter((i) => i.isPrivate).length,
        total_views: this.images.reduce((n, i) => n + i.views, 0) * 1000,
      });
    }
    if (path === "/api/stats/views") return this.json(route, this.viewsData);
    if (path === "/api/stats/country-views") return this.json(route, this.countryViews);
    if (path === "/api/stats/recent-views") return this.json(route, { views: this.recentViews });
    if (path === "/api/stats/disk-usage") return this.json(route, this.disk);

    const stats = /^\/api\/stats\/(\d+)$/.exec(path);
    if (stats) {
      const img = this.images.find((i) => i.id === Number(stats[1]));
      if (!img) return this.text(route, "Image not found", 404);
      return this.json(route, { image: img, views: this.imageViews[img.id] ?? [] });
    }

    const proxy = /^\/api\/proxy\/([^.]+)\.(\w+)$/.exec(path);
    if (proxy) {
      if (proxy[1].startsWith("broken")) return this.text(route, "Image not found", 404);
      return route.fulfill({ status: 200, contentType: "image/png", body: PNG });
    }

    return this.text(route, `Unmocked ${method} ${path}`, 404);
  }
}
