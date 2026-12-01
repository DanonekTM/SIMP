package config_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sharex/internal/config"
	"sharex/internal/testutil"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadConfig(t *testing.T) {
	cfg := testutil.Config(t)
	if cfg.App.Port != 3000 || cfg.User.Username != testutil.Username {
		t.Fatalf("unexpected config: %+v", cfg.App)
	}
	for _, dir := range []string{cfg.Storage.BasePath, cfg.Logging.LogDir} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("LoadConfig should create %s: %v", dir, err)
		}
	}
	if n, _ := cfg.GetMaxFileSize(); n != 1<<20 {
		t.Errorf("max file size = %d", n)
	}
	if n, _ := cfg.GetMaxStorage(); n != 10<<20 || cfg.IsFullStorageAllowed() || cfg.GetStorageLimit() != "10MB" {
		t.Errorf("storage limit wrong: %d %v %s", n, cfg.IsFullStorageAllowed(), cfg.GetStorageLimit())
	}
	cfg.Storage.MaxStorage = "FULL"
	if n, _ := cfg.GetMaxStorage(); n != -1 || !cfg.IsFullStorageAllowed() || cfg.GetStorageLimit() != "FULL" {
		t.Error("FULL storage not recognised")
	}
}

func TestLoadConfigErrors(t *testing.T) {
	if _, err := config.LoadConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing file should fail")
	}
	if _, err := config.LoadConfig(write(t, "app: [unclosed")); err == nil {
		t.Error("bad yaml should fail")
	}
	dir := t.TempDir()
	base := testutil.ConfigYAML(dir)
	for name, bad := range map[string][2]string{
		"max_file_size": {`max_file_size: "1MB"`, `max_file_size: "huge"`},
		"max_log_size":  {`max_log_size: "1MB"`, `max_log_size: "1XB"`},
		"max_storage":   {`max_storage: "10MB"`, `max_storage: "lots"`},
	} {
		if _, err := config.LoadConfig(write(t, strings.Replace(base, bad[0], bad[1], 1))); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
	// storage dir can't be created where a file already exists
	blocker := filepath.Join(dir, "blocker")
	os.WriteFile(blocker, nil, 0o600)
	if _, err := config.LoadConfig(write(t, strings.Replace(base, dir+"/storage", blocker+"/storage", 1))); err == nil {
		t.Error("uncreatable storage dir should fail")
	}
	if _, err := config.LoadConfig(write(t, strings.Replace(base, dir+"/logs", blocker+"/logs", 1))); err == nil {
		t.Error("uncreatable log dir should fail")
	}
}

func TestWeakSecrets(t *testing.T) {
	cfg := testutil.Config(t)
	if weak := cfg.WeakSecrets(); len(weak) != 0 {
		t.Fatalf("test config flagged as weak: %v", weak)
	}
	cfg.App.JWTSecret = "your-secret-key-here"
	cfg.App.UploadKey = "your-upload-key"
	cfg.User.Password = "password"
	weak := cfg.WeakSecrets()
	if len(weak) != 3 || !slices.ContainsFunc(weak, func(s string) bool { return strings.HasPrefix(s, "app.jwt_secret") }) {
		t.Fatalf("WeakSecrets = %v", weak)
	}
	cfg.App.JWTSecret = "short-but-not-default"
	if !strings.HasPrefix(cfg.WeakSecrets()[0], "app.jwt_secret") {
		t.Error("short jwt secret should be weak")
	}
}

func TestProxyConfig(t *testing.T) {
	dir := t.TempDir()
	base := testutil.ConfigYAML(dir)
	ip := func(cfg *config.Config, remote, cf string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("CF-Connecting-IP", cf)
		return cfg.ClientIP().IP(r)
	}

	// no proxy section: Cloudflare is trusted by default
	cfg, err := config.LoadConfig(write(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if got := ip(cfg, "172.64.0.1:443", "203.0.113.5"); got != "203.0.113.5" {
		t.Errorf("default should trust Cloudflare, got %s", got)
	}
	if got := ip(cfg, "198.51.100.1:443", "203.0.113.5"); got != "198.51.100.1" {
		t.Errorf("non-Cloudflare peer must not be trusted, got %s", got)
	}

	// explicitly no proxies: headers ignored
	cfg, err = config.LoadConfig(write(t, base+"proxy:\n  trusted_proxies: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := ip(cfg, "172.64.0.1:443", "203.0.113.5"); got != "172.64.0.1" {
		t.Errorf("empty trusted_proxies must trust nobody, got %s", got)
	}

	if _, err := config.LoadConfig(write(t, base+"proxy:\n  trusted_proxies: [\"not-an-ip\"]\n  client_ip_header: X-Real-IP\n")); err == nil {
		t.Error("invalid proxy entry should fail")
	}
	// a Config not built by LoadConfig trusts no proxy
	if got := ip(&config.Config{}, "172.64.0.1:443", "203.0.113.5"); got != "172.64.0.1" {
		t.Errorf("zero config trusted a proxy: %s", got)
	}
	if err := cfg.SetProxy([]string{"bad"}, "X"); err == nil {
		t.Error("SetProxy should validate")
	}
}

func TestDefaultAllowedExtensions(t *testing.T) {
	dir := t.TempDir()
	base := testutil.ConfigYAML(dir)
	i := strings.Index(base, "  allowed_extensions:")
	j := strings.Index(base[i:], "\n") + i + 1
	cfg, err := config.LoadConfig(write(t, base[:i]+base[j:]))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ExtensionAllowed("WEBP") || !cfg.ExtensionAllowed("psd") || cfg.ExtensionAllowed("jfif") {
		t.Errorf("defaults: %v", cfg.Storage.AllowedExtensions)
	}
}
