package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sharex/internal/testutil"
)

func requireNonRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission tests don't work as root")
	}
}

// failOn makes the given SQL operation on images fail, like a full disk or a locked DB would.
func failOn(t *testing.T, e *env, op string) {
	t.Helper()
	if _, err := e.db.Exec(`CREATE TRIGGER fail_` + op + ` BEFORE ` + op + ` ON images BEGIN SELECT RAISE(FAIL, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
}

func TestUploadEdgeCases(t *testing.T) {
	e := newEnv(t, nil)
	if res := e.do("POST", "/api/upload", strings.NewReader(`{"not":"multipart"}`), map[string]string{"Content-Type": "application/json"}); res.StatusCode != 400 {
		t.Errorf("non-multipart upload: %d", res.StatusCode)
	}
	// just over max_file_size, but within the body slack: rejected after parsing
	if res := e.upload("file", "big.png", append(pngBytes(), make([]byte, 1<<20)...), testutil.UploadKey); res.StatusCode != 400 || !strings.Contains(body(res), "too large") {
		t.Errorf("file over max_file_size: %d", res.StatusCode)
	}

	// the DB insert fails after the file was written: the file is removed again
	failOn(t, e, "INSERT")
	if res := e.upload("file", "a.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("insert failure: %d", res.StatusCode)
	}
	var files []string
	filepath.Walk(e.cfg.Storage.BasePath, func(p string, info os.FileInfo, _ error) error {
		if info != nil && !info.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Errorf("orphan files left: %v", files)
	}
}

func TestUploadUnwritableDayDir(t *testing.T) {
	requireNonRoot(t)
	e := newEnv(t, nil)
	u := e.uploadOK("first.png", pngBytes())
	img, _ := e.db.GetImageByID(u.ID)
	day := filepath.Join(e.cfg.Storage.BasePath, img.UploadedAt.Format("2006/01/02"))
	os.Chmod(day, 0o555)
	t.Cleanup(func() { os.Chmod(day, 0o755) })
	if res := e.upload("file", "second.png", pngBytes(), testutil.UploadKey); res.StatusCode != 500 {
		t.Errorf("unwritable day dir: %d", res.StatusCode)
	}
}

func TestDeleteFailures(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	u := e.uploadOK("d.png", pngBytes())
	img, _ := e.db.GetImageByID(u.ID)
	path := filepath.Join(e.cfg.Storage.BasePath, img.UploadedAt.Format("2006/01/02"), u.UUID+".png")

	// the stored file can't be removed (a non-empty directory sits there)
	os.Remove(path)
	os.MkdirAll(filepath.Join(path, "x"), 0o755)
	if res := e.csrfDo("DELETE", "/api/delete/"+itoa(u.ID), nil); res.StatusCode != 500 {
		t.Errorf("undeletable file: %d", res.StatusCode)
	}
	os.RemoveAll(path)

	failOn(t, e, "DELETE")
	if res := e.csrfDo("DELETE", "/api/delete/"+itoa(u.ID), nil); res.StatusCode != 500 {
		t.Errorf("DB delete failure: %d", res.StatusCode)
	}
}

func TestStatsAndPrivacyDBFailures(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	u := e.uploadOK("s.png", pngBytes())

	// a view row the app can't read (NULL country): the stats endpoint fails cleanly
	e.db.AddImageView(u.ID, "1.1.1.1", "US", "ua")
	e.db.Exec(`UPDATE image_views SET country = NULL`)
	if res := e.do("GET", "/api/stats/"+itoa(u.ID), nil, nil); res.StatusCode != 500 {
		t.Errorf("unreadable views: %d", res.StatusCode)
	}

	failOn(t, e, "UPDATE")
	if res := e.csrfDo("POST", "/api/privacy/"+itoa(u.ID), strings.NewReader(`{"isPrivate":true}`)); res.StatusCode != 500 {
		t.Errorf("privacy update failure: %d", res.StatusCode)
	}
}

func TestMissingWhitelistedStaticFile(t *testing.T) {
	e := newEnv(t, nil)
	os.Remove("frontend/static/logo.svg")
	if res := e.do("GET", "/logo.svg", nil, nil); res.StatusCode != 404 {
		t.Errorf("missing logo.svg: %d", res.StatusCode)
	}
}
