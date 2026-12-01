// Package testutil builds real config/logger/DB instances in a temp dir for tests.
package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sharex/internal/config"
	"sharex/internal/storage"
	"sharex/internal/utils"
)

const (
	Username  = "admin@example.com"
	Password  = "test-password"
	UploadKey = "test-upload-key"
	JWTSecret = "test-jwt-secret-0123456789abcdef0123"
)

const baseConfig = `
app:
  environment: development
  port: 3000
  domain: "localhost:3000"
  jwt_secret: "` + JWTSecret + `"
  max_file_size: "1MB"
  uuid_format: "^[A-Za-z0-9]{10}$"
  upload_key: "` + UploadKey + `"
  ipinfo_token: "tok"
  enable_ip_tracking: false
user:
  username: "` + Username + `"
  password: "` + Password + `"
database:
  file: "DIR/test.db"
storage:
  base_path: "DIR/storage"
  max_storage: "10MB"
  allowed_extensions: ["jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "mp4", "webm", "tiff", "tif", "mpeg", "mpg", "psd", "xcf", ".BLEND"]
logging:
  enabled: true
  log_dir: "DIR/logs"
  debug: {enabled: true, console_output: false, file: "debug.log"}
  info: {enabled: true, console_output: false, file: "info.log"}
  warn: {enabled: true, console_output: false, file: "warn.log"}
  error: {enabled: true, console_output: false, file: "error.log"}
  max_log_size: "1MB"
  max_log_age: 7
  compress_logs: true
  cleanup_schedule: 30
cors:
  enabled: true
  allowed_origins: ["http://allowed.test"]
  allowed_methods: ["GET", "POST", "DELETE"]
  allowed_headers: ["Content-Type", "X-CSRF-Token"]
rate_limit:
  enabled: false
  redis_url: ""
  default_rate: {requests: 100, period: 60}
  routes:
    "/api/login": {requests: 2, period: 60}
`

// ConfigYAML returns the base config with every path inside dir.
func ConfigYAML(dir string) string {
	return strings.ReplaceAll(baseConfig, "DIR", filepath.ToSlash(dir))
}

// Config writes the base config into a temp dir and loads it through config.LoadConfig.
func Config(t testing.TB) *config.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(ConfigYAML(dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Logger returns a file-backed logger for cfg, closed at test end.
func Logger(t testing.TB, cfg *config.Config) *utils.Logger {
	t.Helper()
	l, err := utils.NewLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// DB opens cfg's database, closed at test end.
func DB(t testing.TB, cfg *config.Config) *storage.DB {
	t.Helper()
	db, err := storage.NewDB(cfg.Database.File)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// ReadLogs returns the concatenated content of every log file of cfg.
func ReadLogs(t testing.TB, cfg *config.Config) string {
	t.Helper()
	var b strings.Builder
	for _, f := range []string{"debug.log", "info.log", "warn.log", "error.log"} {
		data, _ := os.ReadFile(filepath.Join(cfg.Logging.LogDir, f))
		b.Write(data)
	}
	return b.String()
}
