package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPasswordUpgradesPlaintext(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password) VALUES ('u', 'secret')`); err != nil {
		t.Fatal(err)
	}
	u, _ := db.GetUser("u")
	if db.CheckPassword(u, "wrong") || !db.CheckPassword(u, "secret") {
		t.Fatal("plaintext check wrong")
	}
	u, _ = db.GetUser("u")
	if !strings.HasPrefix(u.Password, "$2") || !db.CheckPassword(u, "secret") || db.CheckPassword(u, "wrong") {
		t.Fatal("password not upgraded to bcrypt")
	}
	if err := db.CreateUser("v", "pw"); err != nil {
		t.Fatal(err)
	}
	v, _ := db.GetUser("v")
	if !strings.HasPrefix(v.Password, "$2") || !db.CheckPassword(v, "pw") {
		t.Fatal("new user not hashed")
	}
}
