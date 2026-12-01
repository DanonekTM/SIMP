package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sharex/internal/storage"
	"sharex/internal/testutil"
)

// workdir creates a temp working dir with config.yaml and a built frontend, and cds into it.
func workdir(t *testing.T, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	cfg := testutil.ConfigYAML(dir)
	if edit != nil {
		cfg = edit(cfg)
	}
	os.WriteFile("config.yaml", []byte(cfg), 0o600)
	os.MkdirAll("frontend/dist", 0o755)
	os.WriteFile("frontend/dist/index.html", []byte("<html>admin</html>"), 0o644)
	return dir
}

func TestSetup(t *testing.T) {
	devnull, _ := os.Open(os.DevNull)
	stdout := os.Stdout
	os.Stdout = devnull // startup banner
	t.Cleanup(func() { os.Stdout = stdout })

	dir := workdir(t, nil)
	srv, cleanup, err := setup("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if srv.Addr != ":3000" {
		t.Errorf("addr %s", srv.Addr)
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest("GET", "/admin/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "admin") {
		t.Errorf("admin page: %d", rec.Code)
	}
	cleanup()

	// the admin user is created once, with a bcrypt hash; a second start reuses it
	db, _ := storage.NewDB(filepath.Join(dir, "test.db"))
	u, _ := db.GetUser(testutil.Username)
	db.Close()
	if u == nil || !strings.HasPrefix(u.Password, "$2") {
		t.Fatalf("admin user not created/hashed: %+v", u)
	}
	_, cleanup, err = setup("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
}

func TestSetupFailures(t *testing.T) {
	devnull, _ := os.Open(os.DevNull)
	stdout := os.Stdout
	os.Stdout = devnull
	t.Cleanup(func() { os.Stdout = stdout })

	cases := map[string]func(string) string{
		"weak secrets in production": func(c string) string {
			c = strings.Replace(c, "environment: development", "environment: production", 1)
			return strings.Replace(c, testutil.JWTSecret, "your-secret-key-here", 1)
		},
		"bad log config": func(c string) string { return strings.Replace(c, "max_log_age: 7", "max_log_age: 0", 1) },
		"password over bcrypt's 72-byte limit": func(c string) string {
			return strings.Replace(c, `password: "`+testutil.Password+`"`, `password: "`+strings.Repeat("p", 80)+`"`, 1)
		},
		"unreachable redis": func(c string) string {
			return strings.Replace(strings.Replace(c, `redis_url: ""`, `redis_url: "redis://127.0.0.1:1"`, 1), "rate_limit:\n  enabled: false", "rate_limit:\n  enabled: true", 1)
		},
	}
	for name, edit := range cases {
		workdir(t, edit)
		if _, _, err := setup("config.yaml"); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}

	workdir(t, nil)
	os.Remove("frontend/dist/index.html")
	if _, _, err := setup("config.yaml"); err == nil || !strings.Contains(err.Error(), "Frontend") {
		t.Errorf("missing frontend: %v", err)
	}

	dir := workdir(t, nil)
	os.MkdirAll(filepath.Join(dir, "test.db"), 0o755) // a directory where the DB file should be
	if _, _, err := setup("config.yaml"); err == nil {
		t.Error("unusable database should fail")
	}

	if _, _, err := setup(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing config should fail")
	}

	// weak secrets outside production only warn
	workdir(t, func(c string) string { return strings.Replace(c, testutil.JWTSecret, "short", 1) })
	_, cleanup, err := setup("config.yaml")
	if err != nil {
		t.Fatalf("development with weak secrets should start: %v", err)
	}
	cleanup()
}

func TestRunReturnsWhenTheServerCantListen(t *testing.T) {
	devnull, _ := os.Open(os.DevNull)
	stdout := os.Stdout
	os.Stdout = devnull
	t.Cleanup(func() { os.Stdout = stdout })

	busy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	workdir(t, func(c string) string { return strings.Replace(c, "port: 3000", fmt.Sprintf("port: %d", port), 1) })
	if err := run("config.yaml"); err == nil || !strings.Contains(err.Error(), "server error") {
		t.Errorf("run with a busy port: %v", err)
	}
	if err := run("missing.yaml"); err == nil {
		t.Error("run without a config should fail")
	}
}

func TestMain_ReportsStartupErrors(t *testing.T) {
	t.Chdir(t.TempDir()) // no config.yaml here
	var got []any
	fatal = func(v ...any) { got = v }
	t.Cleanup(func() { fatal = log.Fatal })
	main()
	if len(got) != 1 || !strings.Contains(fmt.Sprint(got[0]), "failed to load config") {
		t.Errorf("main reported %v", got)
	}
}
