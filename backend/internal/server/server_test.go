package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sharex/internal/config"
	"sharex/internal/handlers"
	"sharex/internal/middleware"
	"sharex/internal/server"
	"sharex/internal/storage"
	"sharex/internal/testutil"
	"sharex/internal/utils"
)

type env struct {
	t      *testing.T
	cfg    *config.Config
	db     *storage.DB
	srv    *httptest.Server
	client *http.Client
}

// newEnv runs the real router (same as main) in a temp working dir with a fake frontend build.
func newEnv(t *testing.T, mutate func(*config.Config)) *env {
	t.Helper()
	cfg := testutil.Config(t)
	// generous login limit so tests can log in repeatedly; TestLoginRateLimit checks the real one
	cfg.RateLimit.Routes = nil
	cfg.RateLimit.DefaultRate.Requests = 1000
	cfg.RateLimit.Routes = map[string]struct {
		Requests int   `yaml:"requests"`
		Period   int64 `yaml:"period"`
	}{"/api/login": {Requests: 1000, Period: 60}}
	if mutate != nil {
		mutate(cfg)
	}
	work := t.TempDir()
	t.Chdir(work)
	files := map[string]string{
		"frontend/dist/index.html":      "<html>admin app</html>",
		"frontend/dist/favicon.ico":     "ico",
		"frontend/dist/assets/app.js":   "console.log(1)",
		"frontend/dist/assets/app.css":  "body{}",
		"frontend/dist/assets/icon.svg": "<svg/>",
		"frontend/static/index.html":    "<html>home page</html>",
		"frontend/static/404.html":      "<html>not found page</html>",
		"frontend/static/logo.svg":      "<svg>logo</svg>",
		"frontend/static/theme.js":      "/* theme */",
	}
	for p, content := range files {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}

	logger := testutil.Logger(t, cfg)
	db := testutil.DB(t, cfg)
	if err := db.CreateUser(cfg.User.Username, cfg.User.Password); err != nil {
		t.Fatal(err)
	}
	rl, err := middleware.NewRateLimiter(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	utils.SetIPInfoLogger(logger)
	srv := httptest.NewServer(server.New(cfg, db, logger, rl))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &env{t: t, cfg: cfg, db: db, srv: srv, client: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (e *env) do(method, path string, body io.Reader, headers map[string]string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { res.Body.Close() })
	return res
}

func (e *env) cookie(name string) string {
	u, _ := url.Parse(e.srv.URL)
	for _, c := range e.client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// csrfDo sends a state-changing request with the CSRF header the frontend would add.
func (e *env) csrfDo(method, path string, body io.Reader) *http.Response {
	return e.do(method, path, body, map[string]string{"X-CSRF-Token": e.cookie("csrf_token"), "Content-Type": "application/json"})
}

func (e *env) login() {
	e.t.Helper()
	res := e.do("POST", "/api/login", strings.NewReader(`{"username":"`+testutil.Username+`","password":"`+testutil.Password+`"}`), nil)
	if res.StatusCode != 200 {
		e.t.Fatalf("login failed: %d", res.StatusCode)
	}
}

func (e *env) upload(field, filename string, data []byte, key string) *http.Response {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if key != "" {
		mw.WriteField("key", key)
	}
	if field != "" {
		fw, _ := mw.CreateFormFile(field, filename)
		fw.Write(data)
	}
	mw.Close()
	return e.do("POST", "/api/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()})
}

type uploaded struct {
	ID       int64  `json:"id"`
	UUID     string `json:"uuid"`
	URL      string `json:"url"`
	FullLink string `json:"full_link"`
}

func (e *env) uploadOK(filename string, data []byte) uploaded {
	e.t.Helper()
	res := e.upload("file", filename, data, testutil.UploadKey)
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		e.t.Fatalf("upload %s: %d %s", filename, res.StatusCode, b)
	}
	var u uploaded
	json.NewDecoder(res.Body).Decode(&u)
	return u
}

func decode[T any](t *testing.T, res *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return v
}

func body(res *http.Response) string {
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func pngBytes() []byte {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.White)
	png.Encode(&b, img)
	return b.Bytes()
}

func gifBytes() []byte {
	var b bytes.Buffer
	gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, 1, 1), []color.Color{color.Black}), nil)
	return b.Bytes()
}

func waitViews(t *testing.T, db *storage.DB, id, want int64) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if img, _ := db.GetImageByID(id); img != nil && img.Views == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	img, _ := db.GetImageByID(id)
	t.Fatalf("views = %d, want %d", img.Views, want)
}

func TestAuthEndpoints(t *testing.T) {
	e := newEnv(t, nil)

	for name, c := range map[string]struct {
		body string
		want int
	}{
		"malformed":      {`{`, 400},
		"unknown user":   {`{"username":"nobody","password":"x"}`, 401},
		"wrong password": {`{"username":"` + testutil.Username + `","password":"nope"}`, 401},
	} {
		if res := e.do("POST", "/api/login", strings.NewReader(c.body), nil); res.StatusCode != c.want {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}

	if res := e.do("GET", "/api/verify", nil, nil); res.StatusCode != 401 {
		t.Errorf("verify without session: %d", res.StatusCode)
	}
	e.login()
	for _, c := range []string{"access_token", "refresh_token", "csrf_token", "upload_key"} {
		if e.cookie(c) == "" {
			t.Errorf("login did not set %s", c)
		}
	}
	if got := decode[map[string]string](t, e.do("GET", "/api/verify", nil, nil)); got["username"] != testutil.Username {
		t.Errorf("verify: %v", got)
	}
	if res := e.csrfDo("POST", "/api/verify", nil); res.StatusCode != 405 {
		t.Errorf("verify POST: %d", res.StatusCode)
	}

	// refresh endpoint
	if res := e.do("GET", "/api/refresh", nil, nil); res.StatusCode != 405 {
		t.Errorf("refresh GET: %d", res.StatusCode)
	}
	if got := decode[map[string]interface{}](t, e.csrfDo("POST", "/api/refresh", nil)); got["success"] != true {
		t.Errorf("refresh: %v", got)
	}

	// verify with a broken access token falls back to the refresh token
	u, _ := url.Parse(e.srv.URL)
	refresh := e.cookie("refresh_token")
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: "access_token", Value: "broken", Path: "/"}})
	if got := decode[map[string]string](t, e.do("GET", "/api/verify", nil, nil)); got["username"] != testutil.Username {
		t.Errorf("verify via refresh: %v", got)
	}
	// a refresh token isn't accepted as an access token; verify falls back to the real
	// refresh cookie instead and issues a fresh access token
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: "access_token", Value: refresh, Path: "/"}})
	if res := e.do("GET", "/api/verify", nil, nil); res.StatusCode != 200 || e.cookie("access_token") == refresh {
		t.Errorf("refresh-as-access: %d", res.StatusCode)
	}
	// broken access + broken refresh
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: "access_token", Value: "broken", Path: "/"}, {Name: "refresh_token", Value: "broken", Path: "/"}})
	if res := e.do("GET", "/api/verify", nil, nil); res.StatusCode != 401 {
		t.Errorf("broken tokens: %d", res.StatusCode)
	}
	if res := e.csrfDo("POST", "/api/refresh", nil); res.StatusCode != 401 {
		t.Errorf("refresh with broken token: %d", res.StatusCode)
	}

	e.login()
	if res := e.do("GET", "/api/logout", nil, nil); res.StatusCode != 405 {
		t.Errorf("logout GET: %d", res.StatusCode)
	}
	if res := e.do("POST", "/api/logout", nil, nil); res.StatusCode != 403 {
		t.Errorf("logout without CSRF: %d", res.StatusCode)
	}
	if res := e.csrfDo("POST", "/api/logout", nil); res.StatusCode != 200 {
		t.Errorf("logout: %d", res.StatusCode)
	}
	if e.cookie("access_token") != "" || e.cookie("upload_key") != "" {
		t.Error("logout did not clear cookies")
	}
	// the csrf cookie is gone too, so state-changing calls are refused outright
	if res := e.csrfDo("POST", "/api/refresh", nil); res.StatusCode != 403 {
		t.Errorf("refresh after logout: %d", res.StatusCode)
	}
}

func TestUploadValidation(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.Storage.MaxStorage = "5KB" })
	img := pngBytes()

	if res := e.do("GET", "/api/upload", nil, nil); res.StatusCode != 405 {
		t.Errorf("GET upload: %d", res.StatusCode)
	}
	if res := e.upload("file", "a.png", img, "wrong"); res.StatusCode != 401 {
		t.Errorf("wrong key: %d", res.StatusCode)
	}
	if res := e.upload("", "", nil, testutil.UploadKey); res.StatusCode != 400 {
		t.Errorf("no file: %d", res.StatusCode)
	}
	if res := e.upload("file", "a.exe", img, testutil.UploadKey); res.StatusCode != 400 || !strings.Contains(body(res), "not allowed") {
		t.Errorf("bad extension: %d", res.StatusCode)
	}
	if res := e.upload("file", "a.png", []byte("<html><script>x</script></html>"), testutil.UploadKey); res.StatusCode != 400 {
		t.Errorf("HTML disguised as png: %d", res.StatusCode)
	}
	if res := e.upload("file", "big.png", make([]byte, 3<<20), testutil.UploadKey); res.StatusCode != 413 {
		t.Errorf("over max_file_size: %d", res.StatusCode)
	}
	if res := e.upload("file", "mid.png", append(pngBytes(), make([]byte, 6000)...), testutil.UploadKey); res.StatusCode != 400 || !strings.Contains(body(res), "storage limit") {
		t.Errorf("over max_storage: %d", res.StatusCode)
	}

	// ShareX sends the file as "img"; the logged-in UI authenticates with the upload_key cookie
	if res := e.upload("img", "sharex.png", img, testutil.UploadKey); res.StatusCode != 200 {
		t.Errorf("img field: %d", res.StatusCode)
	}
	e.login()
	if res := e.upload("file", "ui.png", img, ""); res.StatusCode != 200 {
		t.Errorf("cookie auth: %d", res.StatusCode)
	}

	// the uploader can't choose the public slug, even with a filename in the UUID format
	u := e.uploadOK("Abcdefghij.png", img)
	if u.UUID == "Abcdefghij" || u.FullLink != "http://localhost:3000/"+u.UUID+".png" {
		t.Errorf("slug taken from filename: %+v", u)
	}

	// no upload key configured: nobody may upload, not even with an empty key
	e.cfg.App.UploadKey = ""
	if res := e.upload("file", "a.png", img, ""); res.StatusCode != 401 {
		t.Errorf("empty configured key: %d", res.StatusCode)
	}
}

func TestUploadErrors(t *testing.T) {
	e := newEnv(t, nil)
	e.cfg.App.MaxFileSize = "bad"
	if res := e.upload("file", "a.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("bad max_file_size: %d", res.StatusCode)
	}
	e.cfg.App.MaxFileSize = "1MB"
	e.cfg.Storage.MaxStorage = "bad"
	if res := e.upload("file", "a.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("bad max_storage: %d", res.StatusCode)
	}
	e.cfg.Storage.MaxStorage = "FULL"
	// storage path is a file: the date directory can't be created
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	e.cfg.Storage.BasePath = blocker
	if res := e.upload("file", "a.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("unwritable storage: %d", res.StatusCode)
	}
	e.cfg.Storage.BasePath = t.TempDir()
	e.db.Close()
	if res := e.upload("file", "a.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("db down: %d", res.StatusCode)
	}
}

func TestPublicImageServing(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.App.EnableIPTracking = true; c.App.Environment = "production" })
	u := e.uploadOK("pic.png", pngBytes())
	if !strings.HasPrefix(u.FullLink, "https://") {
		t.Errorf("production full_link should be https: %s", u.FullLink)
	}

	res := e.do("GET", u.URL, nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Cache-Control") != "public, no-cache" {
		t.Fatalf("public image: %d %v", res.StatusCode, res.Header)
	}
	waitViews(t, e.db, u.ID, 1)
	// the same viewer refreshing doesn't inflate the count
	e.do("GET", u.URL, nil, nil)
	e.do("GET", u.URL, nil, nil)
	time.Sleep(100 * time.Millisecond)
	waitViews(t, e.db, u.ID, 1)
	// views from the admin UI are not counted
	e.do("GET", u.URL, nil, map[string]string{"Referer": e.srv.URL + "/admin/images"})
	time.Sleep(100 * time.Millisecond)
	waitViews(t, e.db, u.ID, 1)
	views, _ := e.db.GetImageViews(u.ID)
	if views[0].Country != "Unknown" || views[0].IP != "127.0.0.1" {
		t.Errorf("view recorded as %+v", views[0])
	}

	for _, p := range []string{"/" + u.UUID + ".jpg", "/nope000000.png", "/a.b.c"} {
		if res := e.do("GET", p, nil, nil); res.StatusCode != 404 || !strings.Contains(body(res), "not found page") {
			t.Errorf("%s should show the 404 page with status 404", p)
		}
	}

	g := e.uploadOK("anim.gif", gifBytes())
	if res := e.do("GET", g.URL, nil, nil); res.Header.Get("Content-Type") != "image/gif" {
		t.Errorf("gif content type: %s", res.Header.Get("Content-Type"))
	}
	waitViews(t, e.db, g.ID, 1)
}

func TestPrivateImages(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	u := e.uploadOK("secret.png", pngBytes())
	path := "/api/privacy/" + itoa(u.ID)

	res := e.csrfDo("POST", path, strings.NewReader(`{"isPrivate":true}`))
	priv := decode[map[string]interface{}](t, res)
	privURL := priv["url"].(string)
	if priv["isPrivate"] != true || !strings.Contains(privURL, "?key=") || len(priv["privateKey"].(string)) != 22 {
		t.Fatalf("privacy toggle: %v", priv)
	}

	for name, p := range map[string]string{
		"no key":     u.URL,
		"wrong key":  u.URL + "?key=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte("guess"))),
		"bad base64": u.URL + "?key=%%%",
	} {
		if res := e.do("GET", p, nil, nil); !strings.Contains(body(res), "not found page") {
			t.Errorf("%s: private image leaked", name)
		}
	}
	res = e.do("GET", privURL, nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Cache-Control"), "no-store") {
		t.Errorf("private link: %d %v", res.StatusCode, res.Header)
	}

	list := decode[map[string][]map[string]interface{}](t, e.do("GET", "/api/list", nil, nil))
	if list["images"][0]["url"] != privURL {
		t.Errorf("list url %v != %s", list["images"][0]["url"], privURL)
	}

	// making it private again rotates the key
	again := decode[map[string]interface{}](t, e.csrfDo("POST", path, strings.NewReader(`{"isPrivate":true}`)))
	if again["url"] == privURL {
		t.Error("key not rotated")
	}
	pub := decode[map[string]interface{}](t, e.csrfDo("POST", path, strings.NewReader(`{"isPrivate":false}`)))
	if pub["isPrivate"] != false || pub["url"] != u.URL {
		t.Errorf("make public: %v", pub)
	}

	for name, c := range map[string]struct {
		method, path, body string
		want               int
	}{
		"GET":      {"GET", path, "", 405},
		"bad id":   {"POST", "/api/privacy/abc", "{}", 400},
		"missing":  {"POST", "/api/privacy/999", "{}", 404},
		"bad body": {"POST", path, "{", 400},
	} {
		if res := e.csrfDo(c.method, c.path, strings.NewReader(c.body)); res.StatusCode != c.want {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
}

func TestProxyAndDelete(t *testing.T) {
	e := newEnv(t, nil)
	u := e.uploadOK("p.png", pngBytes())
	proxy := "/api/proxy/" + u.UUID + ".png"
	if res := e.do("GET", proxy, nil, nil); res.StatusCode != 401 {
		t.Errorf("proxy without session: %d", res.StatusCode)
	}
	e.login()
	res := e.do("GET", proxy, nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("proxy: %d %v", res.StatusCode, res.Header)
	}
	for p, want := range map[string]int{
		"/api/proxy/noext": 400, "/api/proxy/nope000000.png": 404, "/api/proxy/" + u.UUID + ".gif": 404,
	} {
		if res := e.do("GET", p, nil, nil); res.StatusCode != want {
			t.Errorf("%s: %d want %d", p, res.StatusCode, want)
		}
	}

	g := e.uploadOK("g.gif", gifBytes())
	if res := e.do("GET", "/api/proxy/"+g.UUID+".gif", nil, nil); res.Header.Get("Content-Type") != "image/gif" {
		t.Errorf("gif proxy content type %s", res.Header.Get("Content-Type"))
	}

	// file deleted from disk behind the app's back
	img, _ := e.db.GetImageByID(g.ID)
	os.Remove(filepath.Join(e.cfg.Storage.BasePath, img.UploadedAt.Format("2006/01/02"), g.UUID+".gif"))
	if res := e.do("GET", "/api/proxy/"+g.UUID+".gif", nil, nil); res.StatusCode != 404 {
		t.Errorf("missing file proxy: %d", res.StatusCode)
	}
	if res := e.do("GET", g.URL, nil, nil); !strings.Contains(body(res), "not found page") {
		t.Error("missing file public: expected 404 page")
	}

	for p, want := range map[string]int{"/api/delete/abc": 400, "/api/delete/999": 404} {
		if res := e.csrfDo("DELETE", p, nil); res.StatusCode != want {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	if res := e.csrfDo("GET", "/api/delete/1", nil); res.StatusCode != 405 {
		t.Errorf("delete GET: %d", res.StatusCode)
	}
	// already-missing file still deletes the record
	if res := e.csrfDo("DELETE", "/api/delete/"+itoa(g.ID), nil); res.StatusCode != 200 {
		t.Errorf("delete with missing file: %d", res.StatusCode)
	}
	if res := e.csrfDo("DELETE", "/api/delete/"+itoa(u.ID), nil); res.StatusCode != 200 {
		t.Errorf("delete: %d", res.StatusCode)
	}
	if got, _ := e.db.GetImageByID(u.ID); got != nil {
		t.Error("image still in DB")
	}
}

func TestStatsEndpoints(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	u := e.uploadOK("s.png", pngBytes())
	e.db.AddImageView(u.ID, "8.8.8.8", "US", "ua")
	e.db.AddImageView(u.ID, "1.1.1.1", "", "ua")
	e.db.AddImageView(u.ID, "1.1.1.1", "unknown", "ua")

	stats := decode[map[string]json.RawMessage](t, e.do("GET", "/api/stats/"+itoa(u.ID), nil, nil))
	var views []map[string]interface{}
	json.Unmarshal(stats["views"], &views)
	names := map[string]bool{}
	for _, v := range views {
		names[v["country_name"].(string)+"/"+v["country_code"].(string)] = true
	}
	if !names["United States/US"] || !names["Unknown/UNKNOWN"] {
		t.Errorf("country mapping: %v", names)
	}

	dash := decode[map[string]int](t, e.do("GET", "/api/stats/dashboard", nil, nil))
	if dash["total_images"] != 1 || dash["total_views"] != 3 {
		t.Errorf("dashboard %v", dash)
	}
	days := decode[[]map[string]interface{}](t, e.do("GET", "/api/stats/views", nil, nil))
	if len(days) != 30 || days[29]["views"].(float64) != 3 {
		t.Errorf("views chart: %d days, last %v", len(days), days[len(days)-1])
	}
	countries := decode[[]map[string]interface{}](t, e.do("GET", "/api/stats/country-views", nil, nil))
	byCode := map[string]string{}
	for _, c := range countries {
		byCode[c["code"].(string)] = c["country"].(string)
	}
	// "", "unknown" and unmapped values all become the Unknown bucket's code
	if byCode["us"] != "United States" || byCode["unknown"] != "Unknown" || len(countries) != 3 {
		t.Errorf("country views %v", countries)
	}
	recent := decode[map[string][]map[string]interface{}](t, e.do("GET", "/api/stats/recent-views", nil, nil))
	if len(recent["views"]) != 3 || recent["views"][0]["imageUuid"] != u.UUID {
		t.Errorf("recent views %v", recent)
	}
	disk := decode[map[string]float64](t, e.do("GET", "/api/stats/disk-usage", nil, nil))
	if disk["total"] <= 0 || disk["used"] <= 0 {
		t.Errorf("disk (limit) %v", disk)
	}
	e.cfg.Storage.MaxStorage = "FULL"
	disk = decode[map[string]float64](t, e.do("GET", "/api/stats/disk-usage", nil, nil))
	if disk["total"] <= 0 || disk["percentage"] <= 0 {
		t.Errorf("disk (FULL) %v", disk)
	}
	conf := decode[map[string]interface{}](t, e.do("GET", "/api/config", nil, nil))
	if conf["max_file_size"] != "1MB" || len(conf) != 3 {
		t.Errorf("config must only expose safe fields: %v", conf)
	}

	for p, want := range map[string]int{"/api/stats/abc": 400, "/api/stats/1/2": 400, "/api/stats/999": 404} {
		if res := e.do("GET", p, nil, nil); res.StatusCode != want {
			t.Errorf("%s: %d want %d", p, res.StatusCode, want)
		}
	}
	for _, p := range []string{"/api/stats/1", "/api/stats/dashboard", "/api/stats/views", "/api/stats/country-views", "/api/stats/recent-views", "/api/stats/disk-usage", "/api/config", "/api/list"} {
		if res := e.csrfDo("POST", p, nil); res.StatusCode != 405 {
			t.Errorf("POST %s: %d", p, res.StatusCode)
		}
	}
	list := decode[map[string][]map[string]interface{}](t, e.do("GET", "/api/list?type=gif&from=2000-01-01&to=2100-01-01", nil, nil))
	if len(list["images"]) != 0 {
		t.Errorf("gif filter: %v", list)
	}
}

func TestDatabaseErrors(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	u := e.uploadOK("x.png", pngBytes())
	e.cfg.Storage.BasePath = "/definitely/not/here"
	e.cfg.Storage.MaxStorage = "FULL"
	if res := e.do("GET", "/api/stats/disk-usage", nil, nil); !strings.Contains(body(res), "error") {
		t.Error("disk usage on a missing path should report an error")
	}
	e.cfg.Storage.MaxStorage = "bad"
	if res := e.do("GET", "/api/stats/disk-usage", nil, nil); !strings.Contains(body(res), "error") {
		t.Error("bad max_storage should report an error")
	}
	e.db.Close()
	// through the full stack, auth needs the DB too and fails closed
	if res := e.do("GET", "/api/list", nil, nil); res.StatusCode != 401 {
		t.Errorf("auth with DB down: %d", res.StatusCode)
	}
	if res := e.do("POST", "/api/login", strings.NewReader(`{"username":"a","password":"b"}`), nil); res.StatusCode != 500 {
		t.Errorf("login with DB down: %d", res.StatusCode)
	}
	if res := e.do("GET", u.URL, nil, nil); !strings.Contains(body(res), "not found page") {
		t.Error("public image with DB down should show the 404 page")
	}

	// the handlers' own error paths, called directly (past the auth middleware)
	h := handlers.NewHandler(e.cfg, e.db, testutil.Logger(t, e.cfg))
	call := func(fn http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"list":      call(h.ListImages, "GET", "/api/list", ""),
		"dashboard": call(h.GetDashboardStats, "GET", "/api/stats/dashboard", ""),
		"views":     call(h.GetViewsData, "GET", "/api/stats/views", ""),
		"stats":     call(h.GetImageStats, "GET", "/api/stats/1", ""),
		"privacy":   call(h.TogglePrivacy, "POST", "/api/privacy/1", "{}"),
		"delete":    call(h.DeleteImage, "DELETE", "/api/delete/1", ""),
		"proxy":     call(h.ServeProxyImage, "GET", "/api/proxy/"+u.UUID+".png", ""),
		"logout":    call(h.Logout, "POST", "/api/logout", ""),
	} {
		if rec.Code != 500 {
			t.Errorf("%s with DB down: %d", name, rec.Code)
		}
	}
	// these degrade to empty data instead of failing the dashboard
	if rec := call(h.GetCountryViews, "GET", "/api/stats/country-views", ""); rec.Body.String() != "[]\n" {
		t.Error("country views should be empty")
	}
	if rec := call(h.GetRecentViews, "GET", "/api/stats/recent-views", ""); !strings.Contains(rec.Body.String(), `"views":[]`) {
		t.Error("recent views should be empty")
	}
	if rec := call(h.GetDiskUsage, "GET", "/api/stats/disk-usage", ""); !strings.Contains(rec.Body.String(), "error") {
		t.Error("disk usage should report the error")
	}
}

func TestFrontendRoutes(t *testing.T) {
	e := newEnv(t, nil)
	cases := []struct {
		path, wantBody, wantType string
		wantCode                 int
	}{
		{"/", "home page", "text/html", 200},
		{"/admin", "admin app", "text/html", 200},
		{"/admin/", "admin app", "text/html", 200},
		{"/admin/dashboard/images", "admin app", "text/html", 200}, // SPA fallback
		{"/admin/assets/app.js", "console.log", "application/javascript", 200},
		{"/assets/app.css", "body{}", "text/css", 200},
		{"/admin/assets/icon.svg", "<svg/>", "image/svg+xml", 200},
		{"/assets/missing.js", "not found page", "text/html", 404},
		{"/theme.js", "theme", "", 200},
		{"/admin/favicon.ico", "ico", "", 200},
		{"/logo.svg", "logo", "image/svg+xml", 200},
		{"/some/page", "not found page", "text/html", 404},
	}
	for _, c := range cases {
		res := e.do("GET", c.path, nil, nil)
		b := body(res)
		if res.StatusCode != c.wantCode || !strings.Contains(b, c.wantBody) || !strings.HasPrefix(res.Header.Get("Content-Type"), c.wantType) {
			t.Errorf("%s: %d %q %s", c.path, res.StatusCode, b, res.Header.Get("Content-Type"))
		}
		if res.Header.Get("X-Frame-Options") != "DENY" || res.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: security headers missing", c.path)
		}
	}
	// pages answer OPTIONS without any CORS headers (cross-origin API access is CORSMiddleware's job)
	if res := e.do("OPTIONS", "/", nil, nil); res.StatusCode != 204 || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("OPTIONS: %d %v", res.StatusCode, res.Header)
	}
	res := e.do("GET", "/", nil, nil)
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("CSP allows inline/eval scripts: %s", csp)
	}
	if res := e.do("GET", "/theme.js", nil, nil); res.StatusCode != 200 || !strings.Contains(body(res), "theme") {
		t.Errorf("theme.js: %d", res.StatusCode)
	}
	os.Remove("frontend/static/404.html")
	if res := e.do("GET", "/some/page", nil, nil); res.StatusCode != 500 {
		t.Errorf("missing 404.html: %d", res.StatusCode)
	}
	if res := e.do("GET", "/nope000000.png", nil, nil); res.StatusCode != 500 {
		t.Errorf("missing 404.html for image: %d", res.StatusCode)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestLogoutRevokesSessions(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	stolenAccess, stolenRefresh := e.cookie("access_token"), e.cookie("refresh_token")
	if res := e.csrfDo("POST", "/api/logout", nil); res.StatusCode != 200 {
		t.Fatalf("logout: %d", res.StatusCode)
	}
	// a copy of the old cookies (e.g. stolen) is useless after logout
	u, _ := url.Parse(e.srv.URL)
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: "access_token", Value: stolenAccess, Path: "/"}, {Name: "refresh_token", Value: stolenRefresh, Path: "/"}})
	for _, p := range []string{"/api/list", "/api/verify"} {
		if res := e.do("GET", p, nil, nil); res.StatusCode != 401 {
			t.Errorf("%s with revoked tokens: %d", p, res.StatusCode)
		}
	}
	e.login()
	if res := e.do("GET", "/api/list", nil, nil); res.StatusCode != 200 {
		t.Errorf("new login after logout: %d", res.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	// rate_limit.enabled is false in the test config: login must still be limited
	e := newEnv(t, func(c *config.Config) {
		c.RateLimit.Routes = map[string]struct {
			Requests int   `yaml:"requests"`
			Period   int64 `yaml:"period"`
		}{"/api/login": {Requests: 3, Period: 60}}
	})
	codes := []int{}
	for i := 0; i < 4; i++ {
		res := e.do("POST", "/api/login", strings.NewReader(`{"username":"x","password":"guess"}`), nil)
		codes = append(codes, res.StatusCode)
	}
	if codes[2] != 401 || codes[3] != 429 {
		t.Errorf("login attempts: %v", codes)
	}
}

func TestBehindTrustedProxy(t *testing.T) {
	// nginx on the same host: trust loopback, read X-Real-IP, honour X-Forwarded-Proto
	e := newEnv(t, func(c *config.Config) {
		c.SetProxy([]string{"loopback"}, "X-Real-IP")
		c.App.EnableIPTracking = true
		c.App.IPRetentionDays = 30
	})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("key", testutil.UploadKey)
	fw, _ := mw.CreateFormFile("file", "p.png")
	fw.Write(pngBytes())
	mw.Close()
	res := e.do("POST", "/api/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType(), "X-Forwarded-Proto": "https"})
	up := decode[uploaded](t, res)
	if !strings.HasPrefix(up.FullLink, "https://") {
		t.Errorf("https behind proxy should give https links: %s", up.FullLink)
	}

	// private address from the proxy header: recorded without an IPinfo lookup
	e.do("GET", up.URL, nil, map[string]string{"X-Real-IP": "10.9.8.7"})
	waitViews(t, e.db, up.ID, 1)
	views, _ := e.db.GetImageViews(up.ID)
	if views[0].IP != "10.9.8.7" {
		t.Errorf("view IP = %q, want the X-Real-IP value", views[0].IP)
	}

	res = e.do("POST", "/api/login", strings.NewReader(`{"username":"`+testutil.Username+`","password":"`+testutil.Password+`"}`), map[string]string{"X-Forwarded-Proto": "https"})
	for _, c := range res.Cookies() {
		if !c.Secure {
			t.Errorf("cookie %s not Secure over https", c.Name)
		}
	}
}
