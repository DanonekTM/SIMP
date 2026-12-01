package utils

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const secret = "unit-test-secret"

func TestTokenPair(t *testing.T) {
	access, refresh := GenerateTokenPair("alice", 7, secret)
	a, err := ValidateToken(access, secret)
	if err != nil || a.Username != "alice" || a.TokenType != AccessToken || a.Version != 7 {
		t.Fatalf("access token: %+v %v", a, err)
	}
	r, err := ValidateToken(refresh, secret)
	if err != nil || r.TokenType != RefreshToken {
		t.Fatalf("refresh token: %+v %v", r, err)
	}
	if _, err := ValidateToken(access, "other-secret"); err == nil {
		t.Error("wrong secret accepted")
	}
	if _, err := ValidateToken("garbage", secret); err == nil {
		t.Error("garbage accepted")
	}
	// alg=none must be rejected
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, &Claims{Username: "x"}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := ValidateToken(none, secret); err == nil {
		t.Error("alg none accepted")
	}
	expired, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, &Claims{
		Username: "x", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))},
	}).SignedString([]byte(secret))
	if _, err := ValidateToken(expired, secret); err == nil {
		t.Error("expired token accepted")
	}
}

func TestCookies(t *testing.T) {
	rec := httptest.NewRecorder()
	SetTokenCookies(rec, "a", "r", true)
	cookies := rec.Result().Cookies()
	if len(cookies) != 2 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("bad cookies: %+v", cookies)
	}
	rec = httptest.NewRecorder()
	ClearTokenCookies(rec, false)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge >= 0 || c.Value != "" {
			t.Errorf("cookie %s not cleared", c.Name)
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	if GetTokenFromCookie(req, "access_token") != "" {
		t.Error("missing cookie should be empty")
	}
	req.AddCookie(&http.Cookie{Name: "access_token", Value: "tok"})
	if GetTokenFromCookie(req, "access_token") != "tok" {
		t.Error("cookie not read")
	}
}

func TestIsPrivateIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "10.1.2.3": true, "192.168.1.1": true, "::1": true, "fd00::1": true,
		"8.8.8.8": false, "2001:4860:4860::8888": false, "not-an-ip": false,
	} {
		if got := IsPrivateIP(ip); got != want {
			t.Errorf("IsPrivateIP(%s) = %v", ip, got)
		}
	}
}

func TestGenerateIDs(t *testing.T) {
	id := GenerateFormattedUUID("^[A-Za-z0-9]{10}$")
	if !regexp.MustCompile("^[A-Za-z0-9]{10}$").MatchString(id) {
		t.Fatalf("uuid %q", id)
	}
	// only ~1 in 6 random IDs starts with a digit, so this goes through the retry loop
	for i := 0; i < 20; i++ {
		if id := GenerateFormattedUUID("^[0-9]"); id[0] < '0' || id[0] > '9' {
			t.Fatalf("retry produced %q", id)
		}
	}
	k1, k2 := GeneratePrivateKey(), GeneratePrivateKey()
	if len(k1) != 22 || k1 == k2 || strings.ContainsAny(k1, "+/=") {
		t.Fatalf("private keys %q %q", k1, k2)
	}
}

func TestSendError(t *testing.T) {
	for want, send := range map[int]func(http.ResponseWriter, string){
		401: SendUnauthorized, 403: SendForbidden, 500: SendInternalError,
	} {
		rec := httptest.NewRecorder()
		send(rec, "nope")
		var body Response
		json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != want || body.Success || body.Error != "nope" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("want %d: got %d %+v", want, rec.Code, body)
		}
	}
}

func TestGetDiskUsage(t *testing.T) {
	var total, free uint64
	if err := GetDiskUsage(t.TempDir(), &total, &free); err != nil || total == 0 || free > total {
		t.Fatalf("disk usage %d/%d %v", free, total, err)
	}
	if err := GetDiskUsage("/definitely/not/here", &total, &free); err == nil {
		t.Error("missing path should fail")
	}
}

func TestFormatBytes(t *testing.T) {
	for in, want := range map[uint64]string{10: "10 B", 2048: "2.0 KB", 3 << 20: "3.0 MB"} {
		if got := formatBytes(in); got != want {
			t.Errorf("formatBytes(%d) = %s", in, got)
		}
	}
}
