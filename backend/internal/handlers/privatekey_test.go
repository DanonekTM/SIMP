package handlers

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"sharex/internal/models"
	"sharex/internal/utils"
)

func TestPrivateKeyRoundTrip(t *testing.T) {
	key := utils.GeneratePrivateKey()
	img := &models.Image{UUID: "abc", Extension: "png", IsPrivate: true, PrivateKey: key}
	u, _ := url.Parse(imageURL(img))
	if !validPrivateKey(u.Query().Get("key"), key) {
		t.Fatalf("link from imageURL rejected: %s", u)
	}
	if validPrivateKey("", key) || validPrivateKey(u.Query().Get("key"), "") || validPrivateKey("Zm9v", key) {
		t.Fatal("bad key accepted")
	}
	// legacy unescaped links: '+' arrives as ' '
	legacy := "~~~" // base64 "fn5+" contains a +
	enc := base64.StdEncoding.EncodeToString([]byte(legacy))
	if !strings.ContainsAny(enc, "+/") {
		t.Skip("fixture no longer exercises +")
	}
	if !validPrivateKey(strings.ReplaceAll(enc, "+", " "), legacy) {
		t.Fatal("legacy link rejected")
	}
}
