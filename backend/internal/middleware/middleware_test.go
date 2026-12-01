package middleware_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"sharex/internal/middleware"
	"sharex/internal/testutil"
	"sharex/internal/utils"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })

func do(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestAuthMiddleware(t *testing.T) {
	cfg := testutil.Config(t)
	db := testutil.DB(t, cfg)
	db.CreateUser("admin", "pw")
	var seenUser string
	h := middleware.AuthMiddleware(cfg, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUser = middleware.Username(r)
		w.WriteHeader(http.StatusTeapot)
	}))
	access, refresh := utils.GenerateTokenPair("admin", 0, cfg.App.JWTSecret)
	ghost, _ := utils.GenerateTokenPair("deleted-user", 0, cfg.App.JWTSecret)
	withCookies := func(path string, cookies map[string]string) *http.Request {
		r := httptest.NewRequest("GET", path, nil)
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		return r
	}

	cases := []struct {
		name    string
		req     *http.Request
		want    int
		refresh bool
	}{
		{"frontend route", withCookies("/admin/", nil), http.StatusTeapot, false},
		{"public api", withCookies("/api/login", nil), http.StatusTeapot, false},
		{"no token", withCookies("/api/list", nil), http.StatusUnauthorized, false},
		{"valid access", withCookies("/api/list", map[string]string{"access_token": access}), http.StatusTeapot, false},
		{"refresh token used as access", withCookies("/api/list", map[string]string{"access_token": refresh}), http.StatusUnauthorized, false},
		{"expired access, no refresh", withCookies("/api/list", map[string]string{"access_token": "bad"}), http.StatusUnauthorized, false},
		{"expired access, bad refresh", withCookies("/api/list", map[string]string{"access_token": "bad", "refresh_token": access}), http.StatusUnauthorized, false},
		{"expired access, valid refresh", withCookies("/api/list", map[string]string{"access_token": "bad", "refresh_token": refresh}), http.StatusTeapot, true},
		{"token for a user that no longer exists", withCookies("/api/list", map[string]string{"access_token": ghost}), http.StatusUnauthorized, false},
	}
	for _, c := range cases {
		rec := do(h, c.req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, rec.Code, c.want)
		}
		if got := len(rec.Result().Cookies()) == 2; got != c.refresh {
			t.Errorf("%s: new cookies issued = %v", c.name, got)
		}
	}
	if seenUser != "admin" {
		t.Errorf("handler saw user %q", seenUser)
	}

	// logout bumps the token version: every token issued before stops working, refresh included
	db.RevokeSessions("admin")
	for name, cookies := range map[string]map[string]string{
		"access":  {"access_token": access},
		"refresh": {"access_token": "bad", "refresh_token": refresh},
	} {
		if rec := do(h, withCookies("/api/list", cookies)); rec.Code != http.StatusUnauthorized {
			t.Errorf("revoked %s token still accepted: %d", name, rec.Code)
		}
	}
	fresh, _ := utils.GenerateTokenPair("admin", 1, cfg.App.JWTSecret)
	if rec := do(h, withCookies("/api/list", map[string]string{"access_token": fresh})); rec.Code != http.StatusTeapot {
		t.Errorf("token with the current version rejected: %d", rec.Code)
	}

	db.Close()
	if rec := do(h, withCookies("/api/list", map[string]string{"access_token": fresh})); rec.Code != http.StatusUnauthorized {
		t.Errorf("DB failure must not authenticate: %d", rec.Code)
	}
}

func TestSecureCookies(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.SetProxy([]string{"loopback"}, "X-Real-IP")
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	if middleware.SecureCookies(cfg, r) {
		t.Error("plain http in development should not be Secure")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if !middleware.SecureCookies(cfg, r) {
		t.Error("https via a trusted proxy should be Secure")
	}
	r.Header.Del("X-Forwarded-Proto")
	cfg.App.Environment = "production"
	if !middleware.SecureCookies(cfg, r) {
		t.Error("production is always Secure")
	}
}

func TestCORSMiddleware(t *testing.T) {
	cfg := testutil.Config(t)
	h := middleware.CORSMiddleware(cfg)(ok)
	req := func(method, origin string) *http.Request {
		r := httptest.NewRequest(method, "/api/list", nil)
		r.Header.Set("Origin", origin)
		return r
	}

	rec := do(h, req("GET", "http://allowed.test"))
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://allowed.test" || rec.Code != http.StatusTeapot {
		t.Errorf("allowed origin: %v", rec.Header())
	}
	rec = do(h, req("OPTIONS", "http://allowed.test"))
	if rec.Code != http.StatusNoContent || !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
	rec = do(h, req("GET", "http://evil.test"))
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("disallowed origin got CORS headers")
	}
	// "*" allows anonymous cross-origin reads, never cookies
	cfg.CORS.AllowedOrigins = []string{"*"}
	rec = do(h, req("GET", "http://evil.test"))
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("wildcard must not allow credentials: %v", rec.Header())
	}
	cfg.CORS.Enabled = false
	if rec = do(h, req("OPTIONS", "http://allowed.test")); rec.Code != http.StatusTeapot {
		t.Error("disabled CORS should pass through")
	}
}

func TestCSRFMiddleware(t *testing.T) {
	h := middleware.CSRFMiddleware(nil)(ok)
	token := middleware.GenerateCSRFToken()
	if len(token) < 40 || token == middleware.GenerateCSRFToken() {
		t.Fatalf("weak csrf token %q", token)
	}
	req := func(method, path, header, cookie string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		if header != "" {
			r.Header.Set("X-CSRF-Token", header)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "csrf_token", Value: cookie})
		}
		return r
	}
	cases := map[string]struct {
		r    *http.Request
		want int
	}{
		"GET skipped":            {req("GET", "/api/list", "", ""), http.StatusTeapot},
		"login exempt":           {req("POST", "/api/login", "", ""), http.StatusTeapot},
		"upload exempt":          {req("POST", "/api/upload", "", ""), http.StatusTeapot},
		"missing header":         {req("POST", "/api/logout", "", token), http.StatusForbidden},
		"missing cookie":         {req("POST", "/api/logout", token, ""), http.StatusForbidden},
		"mismatch":               {req("DELETE", "/api/delete/1", token, "other"), http.StatusForbidden},
		"matching double-submit": {req("DELETE", "/api/delete/1", token, token), http.StatusTeapot},
	}
	for name, c := range cases {
		if rec := do(h, c.r); rec.Code != c.want {
			t.Errorf("%s: got %d want %d", name, rec.Code, c.want)
		}
	}
}

func TestLoggingMiddlewareRedacts(t *testing.T) {
	cfg := testutil.Config(t)
	logger := testutil.Logger(t, cfg)
	h := middleware.LoggingMiddleware(cfg, logger)(ok)
	r := httptest.NewRequest("POST", "/a.png?key=s3cret-key&x=1", strings.NewReader(`{"password":"hunter2"}`))
	r.Header.Set("Cookie", "access_token=jwt-value")
	r.Header.Set("Authorization", "Bearer abc")
	if rec := do(h, r); rec.Code != http.StatusTeapot {
		t.Fatalf("status %d", rec.Code)
	}
	logs := testutil.ReadLogs(t, cfg)
	for _, secret := range []string{"hunter2", "s3cret-key", "jwt-value", "Bearer abc"} {
		if strings.Contains(logs, secret) {
			t.Errorf("log leaked %q", secret)
		}
	}
	if !strings.Contains(logs, `"status":418`) || !strings.Contains(logs, "[REDACTED]") {
		t.Errorf("request not logged as expected: %s", logs)
	}
}

func TestRateLimiter(t *testing.T) {
	cfg := testutil.Config(t)
	logger := testutil.Logger(t, cfg)

	// disabled: everything passes, except login, which is always limited (in memory)
	rl, err := middleware.NewRateLimiter(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	h0 := rl.RateLimitMiddleware()(ok)
	for i := 0; i < 50; i++ {
		if rec := do(h0, httptest.NewRequest("GET", "/", nil)); rec.Code != http.StatusTeapot {
			t.Fatal("disabled limiter blocked a page request")
		}
	}
	login := func() int { return do(h0, httptest.NewRequest("POST", "/api/login", nil)).Code }
	if login() != http.StatusTeapot || login() != http.StatusTeapot || login() != http.StatusTooManyRequests {
		t.Error("login must stay limited (configured 2/min) with rate limiting disabled")
	}
	// no /api/login route configured: built-in fallback of 10/min
	cfg.RateLimit.Routes = nil
	h1 := rl.RateLimitMiddleware()(ok)
	codes := map[int]int{}
	for i := 0; i < 11; i++ {
		r := httptest.NewRequest("POST", "/api/login", nil)
		r.RemoteAddr = "192.0.2.50:1"
		codes[do(h1, r).Code]++
	}
	if codes[http.StatusTeapot] != 10 || codes[http.StatusTooManyRequests] != 1 {
		t.Errorf("login fallback limit: %v", codes)
	}
	rl.Close()

	cfg.RateLimit.Enabled = true
	cfg.RateLimit.RedisURL = "redis://127.0.0.1:1"
	if _, err := middleware.NewRateLimiter(cfg, logger); err == nil {
		t.Fatal("unreachable redis should fail")
	}

	mr := miniredis.RunT(t)
	cfg.RateLimit.RedisURL = "redis://" + mr.Addr()
	cfg.RateLimit.DefaultRate.Requests = 3
	cfg.RateLimit.Routes = map[string]struct {
		Requests int   `yaml:"requests"`
		Period   int64 `yaml:"period"`
	}{
		"/api":        {Requests: 50, Period: 60},
		"/api/delete": {Requests: 1, Period: 60},
	}
	rl, err = middleware.NewRateLimiter(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer rl.Close()
	h := rl.RateLimitMiddleware()(ok)
	req := func(path, ip string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = ip + ":1000"
		return do(h, r).Code
	}

	for i := 0; i < 3; i++ {
		if c := req("/page", "10.0.0.1"); c != http.StatusTeapot {
			t.Fatalf("request %d blocked early", i)
		}
	}
	if c := req("/page", "10.0.0.1"); c != http.StatusTooManyRequests {
		t.Error("default limit not enforced")
	}
	if c := req("/page", "10.0.0.2"); c != http.StatusTeapot {
		t.Error("limit should be per client IP")
	}
	// longest prefix wins: /api/delete/7 is limited to 1, even though /api allows 50
	if req("/api/delete/7", "10.0.0.3") != http.StatusTeapot || req("/api/delete/7", "10.0.0.3") != http.StatusTooManyRequests {
		t.Error("prefix route limit not applied")
	}
	if ttl := mr.TTL("rate_limit:/page:10.0.0.1"); ttl <= 0 || ttl > 60*time.Second {
		t.Errorf("window expiry not set: %v", ttl)
	}

	// a forged header from a direct client doesn't change the bucket (default: trust Cloudflare only)...
	r := httptest.NewRequest("GET", "/x", nil)
	r.RemoteAddr = "198.51.100.1:5"
	r.Header.Set("CF-Connecting-IP", "1.1.1.1")
	do(h, r)
	// ...but the same header from a Cloudflare edge does
	r = httptest.NewRequest("GET", "/x", nil)
	r.RemoteAddr = "172.64.0.1:443"
	r.Header.Set("CF-Connecting-IP", "3.3.3.3")
	do(h, r)
	for key, want := range map[string]bool{"rate_limit:/x:198.51.100.1": true, "rate_limit:/x:1.1.1.1": false, "rate_limit:/x:3.3.3.3": true} {
		if mr.Exists(key) != want {
			t.Errorf("key %s exists=%v, want %v", key, !want, want)
		}
	}

	// Redis going away falls back to the in-memory counter (still limits, never takes the site down)
	mr.Close()
	if c := req("/page", "10.0.0.9"); c != http.StatusTeapot {
		t.Error("redis failure should fall back to memory, not block")
	}
	for i := 0; i < 3; i++ {
		req("/page", "10.0.0.9")
	}
	if c := req("/page", "10.0.0.9"); c != http.StatusTooManyRequests {
		t.Error("in-memory fallback should still limit")
	}
}

func TestMemoryLimiterSweepsExpiredWindows(t *testing.T) {
	cfg := testutil.Config(t)
	logger := testutil.Logger(t, cfg)
	// zero-second windows expire immediately, so the sweep has something to delete
	cfg.RateLimit.Routes = map[string]struct {
		Requests int   `yaml:"requests"`
		Period   int64 `yaml:"period"`
	}{"/api/login": {Requests: 5, Period: 0}}
	rl, _ := middleware.NewRateLimiter(cfg, logger)
	h := rl.RateLimitMiddleware()(ok)
	for i := 0; i < 10002; i++ {
		r := httptest.NewRequest("POST", "/api/login", nil)
		r.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:1", i/65536, (i/256)%256, i%256)
		do(h, r)
	}
}

func TestRedisDefaultAddress(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.RateLimit.Enabled = true
	cfg.RateLimit.RedisURL = "" // falls back to localhost:6379
	if rl, err := middleware.NewRateLimiter(cfg, testutil.Logger(t, cfg)); err == nil {
		rl.Close() // a local Redis happens to be running
	}
}
