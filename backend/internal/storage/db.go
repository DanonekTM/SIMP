package storage

import (
	"database/sql"
	"strings"
	"time"

	"sharex/internal/models"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/bcrypt"
)

type DB struct {
	*sql.DB
}

func NewDB(dbPath string) (*DB, error) {
	// Busy timeout so concurrent writes wait instead of failing with "database is locked".
	// Not WAL: Docker mounts simp.db as a single file, and WAL's -wal/-shm side files would
	// then live inside the container and could lose recent writes when it is recreated.
	// (sql.Open only validates the driver name, which is registered above, so it can't fail.)
	db, _ := sql.Open("sqlite3", "file:"+dbPath+"?_busy_timeout=5000")
	if err := initSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db}, nil
}

func initSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS images (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		uuid TEXT UNIQUE NOT NULL,
		filename TEXT NOT NULL,
		extension TEXT NOT NULL,
		size INTEGER NOT NULL,
		uploaded_at DATETIME NOT NULL,
		is_private BOOLEAN NOT NULL DEFAULT 0,
		private_key TEXT,
		views INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS image_views (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		image_id INTEGER NOT NULL,
		ip TEXT NOT NULL,
		country TEXT,
		user_agent TEXT,
		viewed_at DATETIME NOT NULL,
		FOREIGN KEY (image_id) REFERENCES images(id)
	);

	CREATE INDEX IF NOT EXISTS idx_image_views_image_id ON image_views(image_id);
	CREATE INDEX IF NOT EXISTS idx_image_views_viewed_at ON image_views(viewed_at);
	CREATE INDEX IF NOT EXISTS idx_images_uploaded_at ON images(uploaded_at);
	`
	if _, err := db.Exec(schema); err != nil {
		return err
	}

	// Migration for databases created before session revocation existed
	_, err := db.Exec(`ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 0`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
		return err
	}
	return nil
}

// queryAll runs a query and scans every row with scan. Returns an empty (non-nil) slice
// when there are no rows, so JSON responses are [] rather than null.
func queryAll[T any](db *DB, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateUser stores the user with a bcrypt hash. Fails for passwords over 72 bytes (bcrypt's limit).
func (db *DB) CreateUser(username, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO users (username, password) VALUES (?, ?)`, username, string(hash))
	return err
}

// EnsureUser creates the user unless it already exists. created reports whether it did.
func (db *DB) EnsureUser(username, password string) (created bool, err error) {
	user, err := db.GetUser(username)
	if err != nil || user != nil {
		return false, err
	}
	return true, db.CreateUser(username, password)
}

// CheckPassword compares in constant time. Plaintext passwords stored by older
// versions are accepted once and upgraded to bcrypt in place.
func (db *DB) CheckPassword(user *models.User, password string) bool {
	if !strings.HasPrefix(user.Password, "$2") {
		if user.Password != password {
			return false
		}
		if hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost); err == nil {
			db.Exec(`UPDATE users SET password = ? WHERE id = ?`, string(hash), user.ID)
		}
		return true
	}
	return bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) == nil
}

func (db *DB) GetUser(username string) (*models.User, error) {
	query := `SELECT id, username, password, token_version FROM users WHERE username = ?`
	user := &models.User{}
	err := db.QueryRow(query, username).Scan(&user.ID, &user.Username, &user.Password, &user.TokenVersion)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return user, err
}

// RevokeSessions invalidates every JWT issued to the user so far (used by logout).
func (db *DB) RevokeSessions(username string) error {
	_, err := db.Exec(`UPDATE users SET token_version = token_version + 1 WHERE username = ?`, username)
	return err
}

// ExpireViewerIPs blanks the IP of views older than cutoff, keeping the counts and countries.
func (db *DB) ExpireViewerIPs(cutoff time.Time) (int64, error) {
	res, err := db.Exec(`UPDATE image_views SET ip = '' WHERE viewed_at < ? AND ip != ''`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (db *DB) CreateImage(image *models.Image) error {
	result, err := db.Exec(`
		INSERT INTO images (uuid, filename, extension, size, uploaded_at, is_private, private_key)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, image.UUID, image.Filename, image.Extension, image.Size, image.UploadedAt, image.IsPrivate, image.PrivateKey)
	if err != nil {
		return err
	}
	image.ID, _ = result.LastInsertId() // SQLite always has a rowid after a successful INSERT
	return nil
}

const imageColumns = `id, uuid, filename, extension, size, uploaded_at, is_private, private_key, views`

func scanImage(row interface{ Scan(...any) error }, image *models.Image) error {
	return row.Scan(&image.ID, &image.UUID, &image.Filename, &image.Extension, &image.Size,
		&image.UploadedAt, &image.IsPrivate, &image.PrivateKey, &image.Views)
}

func (db *DB) getImageWhere(where string, arg any) (*models.Image, error) {
	image := &models.Image{}
	err := scanImage(db.QueryRow(`SELECT `+imageColumns+` FROM images WHERE `+where, arg), image)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return image, err
}

func (db *DB) GetImage(uuid string) (*models.Image, error) { return db.getImageWhere("uuid = ?", uuid) }

func (db *DB) GetImageByID(id int64) (*models.Image, error) { return db.getImageWhere("id = ?", id) }

// AddImageView records a view and bumps the image's counter (one Exec, so one round trip).
func (db *DB) AddImageView(imageID int64, ip, country, userAgent string) error {
	_, err := db.Exec(`
		INSERT INTO image_views (image_id, ip, country, user_agent, viewed_at) VALUES (?, ?, ?, ?, ?);
		UPDATE images SET views = views + 1 WHERE id = ?;
	`, imageID, ip, country, userAgent, time.Now(), imageID)
	return err
}

func (db *DB) GetImageViews(imageID int64) ([]models.ImageView, error) {
	return queryAll(db, func(rows *sql.Rows, v *models.ImageView) error {
		return rows.Scan(&v.ID, &v.ImageID, &v.IP, &v.Country, &v.UserAgent, &v.ViewedAt)
	}, `
		SELECT id, image_id, ip, country, user_agent, viewed_at
		FROM image_views
		WHERE image_id = ?
		ORDER BY viewed_at DESC
	`, imageID)
}

// ListImages returns uploads newest first, optionally limited to an upload date range
// (dateTo inclusive). Filtering by type happens in the handler via the filetypes registry.
func (db *DB) ListImages(dateFrom, dateTo string) ([]models.Image, error) {
	query := `SELECT ` + imageColumns + ` FROM images WHERE 1=1`
	args := []any{}

	if dateFrom != "" {
		query += " AND uploaded_at >= ?"
		args = append(args, dateFrom)
	}
	if dateTo != "" {
		// stored timestamps include the time, so compare against the start of the next day
		query += " AND uploaded_at < ?"
		if end, err := time.Parse("2006-01-02", dateTo); err == nil {
			dateTo = end.AddDate(0, 0, 1).Format("2006-01-02")
		}
		args = append(args, dateTo)
	}
	query += " ORDER BY uploaded_at DESC"

	return queryAll(db, func(rows *sql.Rows, image *models.Image) error {
		return scanImage(rows, image)
	}, query, args...)
}

func (db *DB) UpdateImage(image *models.Image) error {
	_, err := db.Exec(`UPDATE images SET is_private = ?, private_key = ? WHERE uuid = ?`,
		image.IsPrivate, image.PrivateKey, image.UUID)
	return err
}

// DeleteImageByID removes the image and its views (one Exec).
func (db *DB) DeleteImageByID(id int64) error {
	_, err := db.Exec(`
		DELETE FROM image_views WHERE image_id = ?;
		DELETE FROM images WHERE id = ?;
	`, id, id)
	return err
}

// GetViewsSince returns view counts per day (YYYY-MM-DD) since the given date, in one query.
func (db *DB) GetViewsSince(date string) (map[string]int64, error) {
	type day struct {
		date  sql.NullString
		views int64
	}
	days, err := queryAll(db, func(rows *sql.Rows, d *day) error {
		return rows.Scan(&d.date, &d.views)
	}, `
		SELECT DATE(viewed_at) AS d, COUNT(*)
		FROM image_views
		WHERE viewed_at >= ?
		GROUP BY d
	`, date)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(days))
	for _, d := range days {
		counts[d.date.String] = d.views
	}
	return counts, nil
}

// GetStorageUsed returns the total size of all stored images in bytes.
func (db *DB) GetStorageUsed() (int64, error) {
	var total int64
	err := db.QueryRow("SELECT COALESCE(SUM(size), 0) FROM images").Scan(&total)
	return total, err
}

// GetCountryViews returns the 10 countries with the most views and their share of those views.
func (db *DB) GetCountryViews() ([]models.CountryViews, error) {
	countries, err := queryAll(db, func(rows *sql.Rows, c *models.CountryViews) error {
		return rows.Scan(&c.Country, &c.Views)
	}, `
		SELECT country, COUNT(*) AS views
		FROM image_views
		WHERE country IS NOT NULL
		GROUP BY country
		ORDER BY views DESC
		LIMIT 10
	`)
	if err != nil {
		return nil, err
	}
	var total int64
	for _, c := range countries {
		total += c.Views
	}
	for i := range countries {
		countries[i].Percentage = float64(countries[i].Views) / float64(total) * 100
	}
	return countries, nil
}

func (db *DB) GetAllRecentViews() ([]models.RecentView, error) {
	return queryAll(db, func(rows *sql.Rows, v *models.RecentView) error {
		return rows.Scan(&v.ID, &v.ImageID, &v.ImageUUID, &v.IP, &v.Country, &v.UserAgent, &v.ViewedAt)
	}, `
		SELECT iv.id, iv.image_id, i.uuid, iv.ip, iv.country, iv.user_agent, iv.viewed_at
		FROM image_views iv
		JOIN images i ON iv.image_id = i.id
		ORDER BY viewed_at DESC
		LIMIT 10
	`)
}

// GetDashboardStats returns the number of images, private images, and total views (one query).
func (db *DB) GetDashboardStats() (total, private, views int64, err error) {
	err = db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(is_private), 0), COALESCE(SUM(views), 0) FROM images
	`).Scan(&total, &private, &views)
	return total, private, views, err
}
