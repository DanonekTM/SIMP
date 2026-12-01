package utils_test

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sharex/internal/testutil"
	"sharex/internal/utils"
)

// silence redirects stdout/stderr (startup banner, console log lines) for the test.
func silence(t *testing.T) {
	t.Helper()
	devnull, _ := os.Open(os.DevNull)
	out, errOut := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = devnull, devnull
	t.Cleanup(func() { os.Stdout, os.Stderr = out, errOut; devnull.Close() })
}

func TestNewLoggerValidation(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.Logging.Enabled = false
	l, err := utils.NewLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	l.Info("dropped", nil) // disabled logger is a no-op
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	for name, mutate := range map[string]func(){
		"cleanup":  func() { cfg.Logging.CleanupSchedule = 0 },
		"badsize":  func() { cfg.Logging.MaxLogSize = "lots" },
		"tinysize": func() { cfg.Logging.MaxLogSize = "10B" },
		"age":      func() { cfg.Logging.MaxLogAge = 0 },
		"dir": func() {
			blocker := filepath.Join(t.TempDir(), "file")
			os.WriteFile(blocker, nil, 0o600)
			cfg.Logging.LogDir = filepath.Join(blocker, "logs")
		},
	} {
		cfg = testutil.Config(t)
		mutate()
		if _, err := utils.NewLogger(cfg); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestLoggerWritesEnabledLevels(t *testing.T) {
	silence(t)
	cfg := testutil.Config(t)
	cfg.Logging.Debug.Enabled = false
	cfg.Logging.Info.ConsoleOutput = true
	cfg.Logging.Warn.ConsoleOutput = true
	cfg.Logging.Error.ConsoleOutput = true
	l := testutil.Logger(t, cfg)
	l.Debug("debug-msg", nil)
	l.Info("info-msg", map[string]interface{}{"k": "v"})
	l.Warn("warn-msg", nil)
	l.Error("error-msg", nil)
	l.Info("unmarshalable", map[string]interface{}{"ch": make(chan int)})

	logs := testutil.ReadLogs(t, cfg)
	for _, want := range []string{`"info-msg"`, `"k":"v"`, `"warn-msg"`, `"error-msg"`, "Failed to marshal log entry"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %s", want)
		}
	}
	if strings.Contains(logs, "debug-msg") {
		t.Error("disabled level was written")
	}

	cfg.Logging.Info.Enabled = false
	l.Info("after-disable", nil)
	if strings.Contains(testutil.ReadLogs(t, cfg), "after-disable") {
		t.Error("level disabled at runtime still logged")
	}
}

func TestLoggerRotatesLargeFiles(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.Logging.MaxLogSize = "1KB"
	l := testutil.Logger(t, cfg)
	big := strings.Repeat("x", 2048)
	l.Info(big, nil)
	l.Info("after-rotation", nil)

	archives, _ := filepath.Glob(filepath.Join(cfg.Logging.LogDir, "archives", "info-*.tar.gz"))
	if len(archives) != 1 {
		t.Fatalf("want 1 archive, got %v", archives)
	}
	data, _ := os.ReadFile(filepath.Join(cfg.Logging.LogDir, "info.log"))
	if strings.Contains(string(data), big) || !strings.Contains(string(data), "after-rotation") {
		t.Error("info.log was not rotated")
	}
	// the archive really contains the old log
	f, _ := os.Open(archives[0])
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "info.log" {
		t.Fatalf("archive header %v %v", hdr, err)
	}
	content, _ := io.ReadAll(tr)
	if !strings.Contains(string(content), big) {
		t.Error("archive lost the rotated content")
	}
}

func TestInitializeLoggerRunsCleanup(t *testing.T) {
	silence(t)
	cfg := testutil.Config(t)
	// big enough that info.log (which receives the rotation messages) isn't itself rotated mid-test
	cfg.Logging.MaxLogSize = "3KB"
	cfg.App.Environment = "production"
	cfg.RateLimit.Enabled = true
	// an oversized log from a previous run is rotated on startup, small ones are left alone
	os.WriteFile(filepath.Join(cfg.Logging.LogDir, "warn.log"), []byte(strings.Repeat("y", 8192)), 0o600)
	// archives older than max_log_age are deleted
	os.MkdirAll(filepath.Join(cfg.Logging.LogDir, "archives"), 0o755)
	old := filepath.Join(cfg.Logging.LogDir, "archives", "old.tar.bz2")
	os.WriteFile(old, []byte("old"), 0o600)
	past := time.Now().AddDate(0, 0, -30)
	os.Chtimes(old, past, past)

	l, err := utils.InitializeLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("old archive not cleaned up")
	}
	archives, _ := filepath.Glob(filepath.Join(cfg.Logging.LogDir, "archives", "warn-*.tar.gz"))
	if len(archives) != 1 {
		t.Errorf("startup rotation missing: %v", archives)
	}
	logs := testutil.ReadLogs(t, cfg)
	for _, want := range []string{"Application started", "Log rotation completed"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %q", want)
		}
	}
}

func TestLogStartupUnreadableStorage(t *testing.T) {
	silence(t)
	cfg := testutil.Config(t)
	cfg.Storage.BasePath = "/definitely/not/here"
	l := testutil.Logger(t, cfg)
	l.LogStartup() // used to panic on the failed disk stats
	if !strings.Contains(testutil.ReadLogs(t, cfg), "Application started") {
		t.Error("startup not logged")
	}
}

func TestInitializeLoggerBadConfig(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.Logging.MaxLogAge = 0
	if _, err := utils.InitializeLogger(cfg); err == nil {
		t.Fatal("expected error")
	}
}

func TestLogErrorFallbacks(t *testing.T) {
	silence(t)
	cfg := testutil.Config(t)
	l := testutil.Logger(t, cfg)
	l.LogErrorForTest("internal failure", errors.New("boom"))
	if !strings.Contains(testutil.ReadLogs(t, cfg), "internal failure") {
		t.Error("logError did not write to error.log")
	}

	// no error.log open yet: logError opens it itself
	cfg2 := testutil.Config(t)
	cfg2.Logging.Error.Enabled = false
	l2 := testutil.Logger(t, cfg2)
	cfg2.Logging.Error.File = "error.log"
	l2.LogErrorForTest("opened on demand", errors.New("x"))
	if !strings.Contains(testutil.ReadLogs(t, cfg2), "opened on demand") {
		t.Error("logError did not open error.log")
	}

	// log dir gone and not recreatable: falls back to stderr without panicking
	cfg3 := testutil.Config(t)
	cfg3.Logging.Error.Enabled = false
	l3 := testutil.Logger(t, cfg3)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	cfg3.Logging.LogDir = filepath.Join(blocker, "logs")
	l3.LogErrorForTest("to stderr", errors.New("x"))
}

func TestStorageInfo(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a"), make([]byte, 100), 0o600)
	os.WriteFile(filepath.Join(dir, "b"), make([]byte, 300), 0o600)
	info := utils.AppStorageInfo(dir)
	if info["total_files"] != 2 || info["total_size"] != uint64(400) || info["avg_file_size"] != uint64(200) {
		t.Errorf("app storage info %v", info)
	}
	if _, ok := utils.AppStorageInfo("/no/such/dir")["error"]; !ok {
		t.Error("missing dir should report an error")
	}
	if _, ok := utils.StorageInfo("/no/such/dir")["error"]; !ok {
		t.Error("missing dir should report an error")
	}
	if utils.StorageInfo(dir)["total_bytes"].(uint64) == 0 {
		t.Error("disk total should be > 0")
	}
}

func TestLogRotator(t *testing.T) {
	dir := t.TempDir()
	r := utils.NewLogRotator(dir, 1024, 7, true)
	if err := r.RotateIfNeeded(filepath.Join(dir, "missing.log")); err != nil {
		t.Error("missing file should be a no-op")
	}
	small := filepath.Join(dir, "small.log")
	os.WriteFile(small, []byte("tiny"), 0o600)
	if err := r.RotateIfNeeded(small); err != nil {
		t.Error(err)
	}
	if archives, _ := filepath.Glob(filepath.Join(dir, "archives", "*")); len(archives) != 0 {
		t.Error("small file should not be archived")
	}
	// archives dir can't be created where a file sits
	os.WriteFile(filepath.Join(dir, "big.log"), make([]byte, 2048), 0o600)
	os.WriteFile(filepath.Join(dir, "archives"), nil, 0o600)
	if err := r.RotateIfNeeded(filepath.Join(dir, "big.log")); err == nil {
		t.Error("expected error when archives is a file")
	}
	if err := utils.NewLogRotator(filepath.Join(dir, "nope"), 1, 1, true).CleanupOldArchives(); err == nil {
		t.Error("missing log dir should fail cleanup")
	}
}

func TestGetIPInfo(t *testing.T) {
	*utils.IPInfoRateLimit = 0
	cfg := testutil.Config(t)

	req := func(ip string) string { return ip }

	utils.SetIPInfoLogger(nil)
	if _, err := utils.GetIPInfo(req("8.8.8.8"), "tok"); err == nil {
		t.Error("nil logger should fail")
	}
	utils.SetIPInfoLogger(testutil.Logger(t, cfg))

	status := http.StatusOK
	body := `{"ip":"8.8.8.8","country":"US"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/8.8.8.8" || r.URL.Query().Get("token") != "tok" {
			t.Errorf("unexpected ipinfo request %s", r.URL)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	*utils.IPInfoBaseURL = srv.URL

	info, err := utils.GetIPInfo(req("8.8.8.8"), "tok")
	if err != nil || info.Country != "US" {
		t.Fatalf("lookup: %+v %v", info, err)
	}
	if info, err := utils.GetIPInfo(req("192.168.1.10"), "tok"); err != nil || info.Country != "Unknown" {
		t.Errorf("private IP: %+v %v", info, err)
	}
	if _, err := utils.GetIPInfo("", "tok"); err == nil {
		t.Error("request without IP should fail")
	}
	for _, s := range []int{http.StatusTooManyRequests, http.StatusInternalServerError} {
		status = s
		if _, err := utils.GetIPInfo(req("8.8.8.8"), "tok"); err == nil {
			t.Errorf("status %d should fail", s)
		}
	}
	status, body = http.StatusOK, "not json"
	if _, err := utils.GetIPInfo(req("8.8.8.8"), "tok"); err == nil {
		t.Error("bad JSON should fail")
	}
	*utils.IPInfoBaseURL = "http://127.0.0.1:1"
	if _, err := utils.GetIPInfo(req("8.8.8.8"), "tok"); err == nil {
		t.Error("unreachable API should fail")
	}
}

// requireNonRoot skips permission-based failure tests: root ignores file permissions.
func requireNonRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission tests don't work as root")
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o755) })
}

func TestLoggerRecoversFromClosedFile(t *testing.T) {
	cfg := testutil.Config(t)
	l := testutil.Logger(t, cfg)
	l.CloseFileForTest(utils.INFO)
	l.Info("after-close", nil)
	if !strings.Contains(testutil.ReadLogs(t, cfg), "after-close") {
		t.Error("logger did not reopen a closed file")
	}
}

func TestLoggerWriteFailureGoesToErrorLog(t *testing.T) {
	silence(t)
	cfg := testutil.Config(t)
	l := testutil.Logger(t, cfg)
	l.CloseFileForTest(utils.WARN)
	path := filepath.Join(cfg.Logging.LogDir, "warn.log")
	os.Remove(path)
	os.Mkdir(path, 0o755) // can't be reopened as a file
	l.Warn("lost", nil)
	if !strings.Contains(testutil.ReadLogs(t, cfg), "Failed to write to log file") {
		t.Error("write failure not reported in error.log")
	}

	// error.log itself broken too: last resort is stderr (must not panic or deadlock)
	l.CloseFileForTest(utils.ERROR)
	errPath := filepath.Join(cfg.Logging.LogDir, "error.log")
	os.Remove(errPath)
	os.Mkdir(errPath, 0o755)
	l.Warn("lost again", nil)
}

func TestLevelEnabledAfterStartup(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.Logging.Debug.Enabled = false
	l := testutil.Logger(t, cfg)
	if l.FileForTest(utils.DEBUG) != nil {
		t.Fatal("disabled level has a file")
	}
	cfg.Logging.Debug.Enabled = true
	l.Debug("late-debug", nil)
	if !strings.Contains(testutil.ReadLogs(t, cfg), "late-debug") {
		t.Error("level enabled at runtime was not written")
	}
}

func TestRotationFailureKeepsLogging(t *testing.T) {
	requireNonRoot(t)
	silence(t)
	cfg := testutil.Config(t)
	cfg.Logging.MaxLogSize = "1KB"
	l := testutil.Logger(t, cfg)
	l.Info(strings.Repeat("x", 2048), nil)
	chmod(t, filepath.Join(cfg.Logging.LogDir, "archives"), 0o555)

	l.Info("still-logging", nil)
	logs := testutil.ReadLogs(t, cfg)
	if !strings.Contains(logs, "Failed to rotate log file") || !strings.Contains(logs, "still-logging") {
		t.Error("failed rotation should be reported and logging should continue")
	}

	// scheduled cleanup hits the same failure, plus an unreadable log dir
	l.RunCleanupForTest()
	chmod(t, cfg.Logging.LogDir, 0o300) // writable, not listable
	l.RunCleanupForTest()
	chmod(t, cfg.Logging.LogDir, 0o755)
	logs = testutil.ReadLogs(t, cfg)
	for _, want := range []string{"Failed to rotate log file during cleanup", "Failed to cleanup old archives"} {
		if !strings.Contains(logs, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestCleanupRoutineRunsOnSchedule(t *testing.T) {
	old := *utils.CleanupUnit
	*utils.CleanupUnit = 10 * time.Millisecond
	t.Cleanup(func() { *utils.CleanupUnit = old })
	cfg := testutil.Config(t)
	cfg.Logging.MaxLogSize = "1KB"
	cfg.Logging.CleanupSchedule = 1
	l := testutil.Logger(t, cfg)
	os.WriteFile(filepath.Join(cfg.Logging.LogDir, "debug.log"), make([]byte, 4096), 0o644)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a, _ := filepath.Glob(filepath.Join(cfg.Logging.LogDir, "archives", "debug-*")); len(a) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = l
	t.Fatal("scheduled cleanup never rotated the oversized log")
}

func TestCloseReportsErrors(t *testing.T) {
	cfg := testutil.Config(t)
	l, err := utils.NewLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	l.CloseFileForTest(utils.INFO) // closing it again fails
	if err := l.Close(); err == nil {
		t.Error("Close should report the failed file close")
	}
}

func TestNewLoggerFileErrors(t *testing.T) {
	cfg := testutil.Config(t)
	os.RemoveAll(filepath.Join(cfg.Logging.LogDir, "archives"))
	os.WriteFile(filepath.Join(cfg.Logging.LogDir, "archives"), nil, 0o644)
	if _, err := utils.NewLogger(cfg); err == nil {
		t.Error("archives path blocked by a file should fail")
	}

	cfg = testutil.Config(t)
	os.Mkdir(filepath.Join(cfg.Logging.LogDir, "info.log"), 0o755)
	if _, err := utils.NewLogger(cfg); err == nil {
		t.Error("a directory where info.log should be must fail")
	}
}

func TestLocalIP(t *testing.T) {
	old := *utils.InterfaceAddrs
	t.Cleanup(func() { *utils.InterfaceAddrs = old })
	*utils.InterfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.1")}, &net.IPNet{IP: net.ParseIP("2001:db8::1")}, &net.IPNet{IP: net.ParseIP("192.0.2.7")}}, nil
	}
	if got := utils.LocalIP(); got != "192.0.2.7" {
		t.Errorf("got %s", got)
	}
	*utils.InterfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no interfaces") }
	if got := utils.LocalIP(); got != "unknown" {
		t.Errorf("got %s", got)
	}
}

func TestRotatorFailures(t *testing.T) {
	requireNonRoot(t)
	dir := t.TempDir()
	r := utils.NewLogRotator(dir, 10, 7, true)
	big := func(name string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, make([]byte, 100), 0o644)
		return p
	}

	// stat fails: parent dir not searchable
	locked := filepath.Join(dir, "locked")
	os.Mkdir(locked, 0o755)
	os.WriteFile(filepath.Join(locked, "a.log"), make([]byte, 100), 0o644)
	chmod(t, locked, 0o000)
	if err := r.RotateIfNeeded(filepath.Join(locked, "a.log")); err == nil {
		t.Error("stat failure should be reported")
	}
	chmod(t, locked, 0o755)

	// unreadable log: the archive can't be written, and no partial archive is left behind
	unreadable := big("unreadable.log")
	chmod(t, unreadable, 0o000)
	if err := r.RotateIfNeeded(unreadable); err == nil {
		t.Error("unreadable log should fail")
	}
	if a, _ := filepath.Glob(filepath.Join(dir, "archives", "unreadable-*")); len(a) != 0 {
		t.Errorf("partial archive left behind: %v", a)
	}

	// a directory "log": opens, but reading fails mid-archive
	os.Mkdir(filepath.Join(dir, "dir.log"), 0o755)
	if err := utils.NewLogRotator(dir, 1, 7, true).RotateIfNeeded(filepath.Join(dir, "dir.log")); err == nil {
		t.Error("read failure should fail the archive")
	}

	// read-only log: archived, but can't be emptied
	readonly := big("readonly.log")
	chmod(t, readonly, 0o444)
	if err := r.RotateIfNeeded(readonly); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("truncate failure: %v", err)
	}

	// old file in a read-only dir can't be deleted
	oldDir := filepath.Join(dir, "old")
	os.Mkdir(oldDir, 0o755)
	old := filepath.Join(oldDir, "x.log")
	os.WriteFile(old, nil, 0o644)
	past := time.Now().AddDate(0, 0, -30)
	os.Chtimes(old, past, past)
	chmod(t, oldDir, 0o555)
	if err := utils.NewLogRotator(oldDir, 10, 7, true).CleanupOldArchives(); err == nil {
		t.Error("undeletable old file should be reported")
	}

	// unreadable archives dir
	chmod(t, filepath.Join(dir, "archives"), 0o300)
	if err := r.CleanupOldArchives(); err == nil {
		t.Error("unreadable archives dir should be reported")
	}
}
