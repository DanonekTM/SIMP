package clientip

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func req(remote string, headers ...string) *httptestRequest {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remote
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

type httptestRequest = http.Request

func TestCloudflare(t *testing.T) {
	r, err := New([]string{"cloudflare"}, "CF-Connecting-IP")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		req  *httptestRequest
		want string
	}{
		{"from cloudflare v4", req("172.64.1.1:443", "CF-Connecting-IP", "203.0.113.9"), "203.0.113.9"},
		{"from cloudflare v6", req("[2606:4700::1]:443", "CF-Connecting-IP", "2001:db8::5"), "2001:db8::5"},
		{"spoofed header from a direct client is ignored", req("198.51.100.7:5000", "CF-Connecting-IP", "1.2.3.4"), "198.51.100.7"},
		{"garbage header falls back to the peer", req("172.64.1.1:443", "CF-Connecting-IP", "nope"), "172.64.1.1"},
		{"other headers are ignored", req("172.64.1.1:443", "X-Forwarded-For", "1.2.3.4"), "172.64.1.1"},
		{"remote addr without port", req("198.51.100.7"), "198.51.100.7"},
	}
	for _, c := range cases {
		if got := r.IP(c.req); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestXForwardedFor(t *testing.T) {
	r, err := New([]string{"loopback", "10.0.0.0/8"}, "x-forwarded-for")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		xff  string
		want string
	}{
		"single hop":                            {"203.0.113.9", "203.0.113.9"},
		"client-supplied value is skipped":      {"6.6.6.6, 203.0.113.9", "203.0.113.9"},
		"trusted hops on the right are skipped": {"203.0.113.9, 10.0.0.5", "203.0.113.9"},
		"all trusted returns the leftmost":      {"10.0.0.9, 10.0.0.5", "10.0.0.9"},
		"garbage stops the walk":                {"203.0.113.9, junk", "127.0.0.1"},
		"missing header":                        {"", "127.0.0.1"},
	}
	for name, c := range cases {
		if got := r.IP(req("127.0.0.1:80", "X-Forwarded-For", c.xff)); got != c.want {
			t.Errorf("%s: got %s want %s", name, got, c.want)
		}
	}
}

func TestNoProxy(t *testing.T) {
	r, err := New(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.IP(req("127.0.0.1:1", "X-Real-IP", "1.1.1.1")); got != "127.0.0.1" {
		t.Errorf("headers must be ignored without trusted proxies: %s", got)
	}
	if r.IsHTTPS(req("127.0.0.1:1", "X-Forwarded-Proto", "https")) {
		t.Error("X-Forwarded-Proto trusted without a proxy")
	}
}

func TestIsHTTPS(t *testing.T) {
	r, _ := New([]string{"192.0.2.1"}, "X-Real-IP")
	if !r.IsHTTPS(req("192.0.2.1:1", "X-Forwarded-Proto", "HTTPS")) {
		t.Error("trusted proxy https not detected")
	}
	if r.IsHTTPS(req("192.0.2.1:1", "X-Forwarded-Proto", "http")) || r.IsHTTPS(req("192.0.2.2:1", "X-Forwarded-Proto", "https")) {
		t.Error("http or untrusted marked as https")
	}
	direct := req("192.0.2.9:1")
	direct.TLS = &tls.ConnectionState{}
	if !r.IsHTTPS(direct) {
		t.Error("direct TLS not detected")
	}
	if got := r.IP(req("192.0.2.1:1", "X-Real-IP", "203.0.113.1")); got != "203.0.113.1" {
		t.Errorf("single-IP trusted, got %s", got)
	}
	if got := r.IP(req("[::1]:1", "X-Real-IP", "203.0.113.1")); got != "::1" {
		t.Errorf("untrusted v6 peer, got %s", got)
	}
}

func TestNewErrors(t *testing.T) {
	for _, entries := range [][]string{{"not-an-ip"}, {"10.0.0.0/99"}} {
		if _, err := New(entries, "X-Real-IP"); err == nil {
			t.Errorf("%v should be rejected", entries)
		}
	}
	if _, err := New([]string{"loopback"}, ""); err == nil {
		t.Error("trusted proxies without a header should be rejected")
	}
	if _, err := New([]string{"::1"}, "X-Real-IP"); err != nil {
		t.Error(err)
	}
}
