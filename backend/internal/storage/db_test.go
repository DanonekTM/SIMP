package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sharex/internal/models"
)

func newDB(t *testing.T) *DB {
	t.Helper()
	db, err := NewDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func addImage(t *testing.T, db *DB, uuid, ext string, size int64, at time.Time, private bool) *models.Image {
	t.Helper()
	img := &models.Image{UUID: uuid, Filename: uuid + "." + ext, Extension: ext, Size: size, UploadedAt: at, IsPrivate: private}
	if err := db.CreateImage(img); err != nil {
		t.Fatal(err)
	}
	return img
}

func TestNewDBBadPath(t *testing.T) {
	if _, err := NewDB(filepath.Join(t.TempDir(), "missing-dir", "t.db")); err == nil {
		t.Error("expected error for a DB in a missing directory")
	}
}

func TestImageCRUD(t *testing.T) {
	db := newDB(t)
	now := time.Now()
	img := addImage(t, db, "aaaaaaaaaa", "png", 100, now, false)
	if img.ID == 0 {
		t.Fatal("ID not set")
	}
	if err := db.CreateImage(&models.Image{UUID: "aaaaaaaaaa", UploadedAt: now}); err == nil {
		t.Error("duplicate uuid accepted")
	}

	got, err := db.GetImage("aaaaaaaaaa")
	if err != nil || got.ID != img.ID || got.Size != 100 {
		t.Fatalf("GetImage: %+v %v", got, err)
	}
	if got, err := db.GetImage("missing"); got != nil || err != nil {
		t.Error("missing uuid should be nil, nil")
	}
	if got, err := db.GetImageByID(999); got != nil || err != nil {
		t.Error("missing id should be nil, nil")
	}

	img.IsPrivate, img.PrivateKey = true, "key"
	if err := db.UpdateImage(img); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetImageByID(img.ID)
	if !got.IsPrivate || got.PrivateKey != "key" {
		t.Errorf("UpdateImage not applied: %+v", got)
	}

	db.AddImageView(img.ID, "1.2.3.4", "US", "ua")
	if err := db.DeleteImageByID(img.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetImageByID(img.ID); got != nil {
		t.Error("image not deleted")
	}
	if views, _ := db.GetImageViews(img.ID); len(views) != 0 {
		t.Error("views not deleted with the image")
	}
}

func TestListImagesFilters(t *testing.T) {
	db := newDB(t)
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v.Add(12 * time.Hour) }
	addImage(t, db, "png0000001", "png", 10, d("2026-11-01"), false)
	addImage(t, db, "gif0000001", "gif", 20, d("2026-11-10"), true)
	addImage(t, db, "jpg0000001", "jpg", 30, d("2026-11-20"), false)

	count := func(from, to string) int {
		images, err := db.ListImages(from, to)
		if err != nil {
			t.Fatal(err)
		}
		return len(images)
	}
	if n := count("", ""); n != 3 {
		t.Errorf("all = %d", n)
	}
	if n := count("2026-11-05", "2026-11-10"); n != 1 {
		t.Errorf("date range = %d (the 'to' day must be inclusive)", n)
	}
	if n := count("", "not-a-date"); n != 3 {
		t.Errorf("unparsable to-date passed through = %d", n)
	}
	images, _ := db.ListImages("", "")
	if images[0].UUID != "jpg0000001" {
		t.Error("images should be newest first")
	}

	total, private, views, err := db.GetDashboardStats()
	if err != nil || total != 3 || private != 1 || views != 0 {
		t.Errorf("dashboard %d %d %d %v", total, private, views, err)
	}
	if used, _ := db.GetStorageUsed(); used != 60 {
		t.Errorf("storage used = %d", used)
	}
}

func TestViews(t *testing.T) {
	db := newDB(t)
	img := addImage(t, db, "aaaaaaaaaa", "png", 1, time.Now(), false)
	for _, c := range []string{"US", "US", "US", "DE"} {
		if err := db.AddImageView(img.ID, "1.1.1.1", c, "ua"); err != nil {
			t.Fatal(err)
		}
	}
	views, err := db.GetImageViews(img.ID)
	if err != nil || len(views) != 4 {
		t.Fatalf("views %d %v", len(views), err)
	}
	got, _ := db.GetImageByID(img.ID)
	if got.Views != 4 {
		t.Errorf("view counter = %d", got.Views)
	}

	countries, err := db.GetCountryViews()
	if err != nil || len(countries) != 2 || countries[0].Country != "US" || countries[0].Percentage != 75 {
		t.Errorf("countries %+v %v", countries, err)
	}
	recent, err := db.GetAllRecentViews()
	if err != nil || len(recent) != 4 || recent[0].ImageUUID != "aaaaaaaaaa" {
		t.Errorf("recent %+v %v", recent, err)
	}
	byDay, err := db.GetViewsSince(time.Now().AddDate(0, 0, -1).Format("2006-01-02"))
	var total int64
	for _, n := range byDay {
		total += n
	}
	if err != nil || total != 4 {
		t.Errorf("views since yesterday = %v %v", byDay, err)
	}
}

func TestClosedDBErrors(t *testing.T) {
	db := newDB(t)
	db.Close()
	if _, err := db.GetUser("x"); err == nil {
		t.Error("GetUser")
	}
	if err := db.CreateUser("x", "y"); err == nil {
		t.Error("CreateUser")
	}
	if _, err := db.ListImages("", ""); err == nil {
		t.Error("ListImages")
	}
	if _, err := db.GetImageViews(1); err == nil {
		t.Error("GetImageViews")
	}
	if err := db.AddImageView(1, "", "", ""); err == nil {
		t.Error("AddImageView")
	}
	if err := db.DeleteImageByID(1); err == nil {
		t.Error("DeleteImageByID")
	}
	if _, err := db.GetViewsSince("2026-01-01"); err == nil {
		t.Error("GetViewsSince")
	}
	if _, err := db.GetCountryViews(); err == nil {
		t.Error("GetCountryViews")
	}
	if _, err := db.GetAllRecentViews(); err == nil {
		t.Error("GetAllRecentViews")
	}
	if _, _, _, err := db.GetDashboardStats(); err == nil {
		t.Error("GetDashboardStats")
	}
	if err := db.CreateImage(&models.Image{}); err == nil {
		t.Error("CreateImage")
	}
}

func TestMigratesOldUsersTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	// users table as created by versions before session revocation
	old.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT UNIQUE NOT NULL, password TEXT NOT NULL)`)
	old.Exec(`INSERT INTO users (username, password) VALUES ('legacy', 'pw')`)
	old.Close()

	db, err := NewDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	u, err := db.GetUser("legacy")
	if err != nil || u == nil || u.TokenVersion != 0 {
		t.Fatalf("migrated user: %+v %v", u, err)
	}
	// re-opening an already migrated DB is a no-op
	db2, err := NewDB(path)
	if err != nil {
		t.Fatal(err)
	}
	db2.Close()
}

func TestRevokeSessions(t *testing.T) {
	db := newDB(t)
	db.CreateUser("u", "pw")
	db.RevokeSessions("u")
	db.RevokeSessions("u")
	if u, _ := db.GetUser("u"); u.TokenVersion != 2 {
		t.Errorf("token version = %d", u.TokenVersion)
	}
}

func TestExpireViewerIPs(t *testing.T) {
	db := newDB(t)
	img := addImage(t, db, "aaaaaaaaaa", "png", 1, time.Now(), false)
	db.AddImageView(img.ID, "1.1.1.1", "US", "ua")
	db.Exec(`UPDATE image_views SET viewed_at = ?`, time.Now().AddDate(0, 0, -100))
	db.AddImageView(img.ID, "2.2.2.2", "US", "ua")

	n, err := db.ExpireViewerIPs(time.Now().AddDate(0, 0, -30))
	if err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
	views, _ := db.GetImageViews(img.ID)
	ips := map[string]bool{}
	for _, v := range views {
		ips[v.IP] = true
	}
	if !ips[""] || !ips["2.2.2.2"] || ips["1.1.1.1"] || len(views) != 2 {
		t.Errorf("views after expiry: %+v", views)
	}
	db.Close()
	if _, err := db.ExpireViewerIPs(time.Now()); err == nil {
		t.Error("closed DB should fail")
	}
}

func TestMigrationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "view.db")
	old, _ := sql.Open("sqlite3", path)
	// "users" is a view here, so the token_version column can't be added
	old.Exec(`CREATE VIEW users AS SELECT 1 AS id, 'a' AS username, 'b' AS password`)
	old.Close()
	if _, err := NewDB(path); err == nil {
		t.Error("a failing migration must fail NewDB")
	}
}

func TestUnreadableRows(t *testing.T) {
	db := newDB(t)
	img := addImage(t, db, "aaaaaaaaaa", "png", 1, time.Now(), false)
	db.AddImageView(img.ID, "1.1.1.1", "US", "ua")
	db.Exec(`UPDATE image_views SET country = NULL`)
	if _, err := db.GetImageViews(img.ID); err == nil {
		t.Error("a row that can't be scanned must be reported")
	}
}

func TestEnsureUser(t *testing.T) {
	db := newDB(t)
	if created, err := db.EnsureUser("u", "pw"); !created || err != nil {
		t.Fatalf("first: %v %v", created, err)
	}
	if created, err := db.EnsureUser("u", "other"); created || err != nil {
		t.Fatalf("second: %v %v", created, err)
	}
	// bcrypt only hashes up to 72 bytes; longer passwords are refused rather than silently cut
	if _, err := db.EnsureUser("long", strings.Repeat("x", 73)); err == nil {
		t.Error("over-long password accepted")
	}
}
