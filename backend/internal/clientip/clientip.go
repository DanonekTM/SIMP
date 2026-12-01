// Package clientip works out which IP address a request really came from.
//
// Behind a reverse proxy every request arrives from the proxy's address, and the real
// client IP travels in a header the proxy sets (CF-Connecting-IP, X-Real-IP,
// X-Forwarded-For). Clients can send those headers too, so a header is only believed
// when the request comes directly from a *trusted* proxy. Everything else uses the
// TCP peer address, which can't be forged.
//
// The client IP drives rate limiting (login brute-force protection) and view
// statistics, and X-Forwarded-Proto from a trusted proxy marks cookies Secure.
//
// Configure it in config.yaml under `proxy:` (see docs/deployment/reverse-proxy.mdx):
//
//	Cloudflare (proxied DNS, orange cloud) - the default:
//	  trusted_proxies: ["cloudflare"]
//	  client_ip_header: "CF-Connecting-IP"
//
//	Cloudflare Tunnel (cloudflared on the same host / in the same compose network):
//	  the tunnel connects from localhost or the Docker network, not from Cloudflare's ranges
//	  trusted_proxies: ["cloudflare", "loopback"]        # or "private" if cloudflared runs in Docker
//	  client_ip_header: "CF-Connecting-IP"
//
//	nginx on the same host (proxy_set_header X-Real-IP $remote_addr;):
//	  trusted_proxies: ["loopback"]
//	  client_ip_header: "X-Real-IP"
//
//	Caddy / Traefik / nginx in another container (they append to X-Forwarded-For):
//	  trusted_proxies: ["private"]                      # or the exact Docker network CIDR
//	  client_ip_header: "X-Forwarded-For"
//
//	ngrok agent on the same host (adds X-Forwarded-For):
//	  trusted_proxies: ["loopback"]
//	  client_ip_header: "X-Forwarded-For"
//
//	No proxy, the app is reached directly:
//	  trusted_proxies: []
//
// Never trust a range your users can connect from directly. If nginx runs on the
// same host and you trust "loopback", nginx must overwrite the header, otherwise a
// client-supplied CF-Connecting-IP is passed straight through.
package clientip

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// Presets usable in trusted_proxies next to plain IPs and CIDRs.
var presets = map[string][]string{
	// https://www.cloudflare.com/ips/ (checked 2026-12-01). Cloudflare announces changes
	// well in advance; add new ranges to trusted_proxies until this list is updated.
	"cloudflare": {
		"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
		"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
		"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
		"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
		"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
		"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
	},
	"loopback": {"127.0.0.0/8", "::1/128"},
	// Docker / LAN networks: only when the proxy runs in another container or on the LAN
	"private": {"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"},
}

// Resolver resolves client IPs according to the trusted proxy configuration.
type Resolver struct {
	trusted []*net.IPNet
	header  string
}

// New builds a Resolver. entries are IPs, CIDRs or preset names; header is the header the
// trusted proxy puts the client IP in ("X-Forwarded-For" is parsed as a list).
func New(entries []string, header string) (*Resolver, error) {
	r := &Resolver{header: http.CanonicalHeaderKey(strings.TrimSpace(header))}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		cidrs, ok := presets[strings.ToLower(entry)]
		if !ok {
			cidrs = []string{entry}
		}
		for _, c := range cidrs {
			if !strings.Contains(c, "/") {
				ip := net.ParseIP(c)
				if ip == nil {
					return nil, fmt.Errorf("invalid trusted proxy %q (want an IP, a CIDR or one of: cloudflare, loopback, private)", entry)
				}
				if ip.To4() != nil {
					c += "/32"
				} else {
					c += "/128"
				}
			}
			_, network, err := net.ParseCIDR(c)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy %q: %w", entry, err)
			}
			r.trusted = append(r.trusted, network)
		}
	}
	if len(r.trusted) > 0 && r.header == "" {
		return nil, fmt.Errorf("client_ip_header is required when trusted_proxies is set")
	}
	return r, nil
}

func (r *Resolver) isTrusted(ip net.IP) bool {
	for _, n := range r.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// peer returns the TCP peer address and whether it is a trusted proxy.
func (r *Resolver) peer(req *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	ip := net.ParseIP(host)
	return host, ip != nil && r.isTrusted(ip)
}

// IP returns the client IP: the header value when the request comes from a trusted
// proxy, otherwise the TCP peer address.
func (r *Resolver) IP(req *http.Request) string {
	peer, trusted := r.peer(req)
	if !trusted {
		return peer
	}
	if r.header == "X-Forwarded-For" {
		// Each proxy appends the address it received the request from, so walk from the
		// right and skip our own proxies; everything left of the first untrusted hop is
		// client-controlled and must be ignored.
		hops := strings.Split(req.Header.Get("X-Forwarded-For"), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			ip := net.ParseIP(strings.TrimSpace(hops[i]))
			if ip == nil {
				break
			}
			if !r.isTrusted(ip) || i == 0 {
				return ip.String()
			}
		}
		return peer
	}
	if ip := net.ParseIP(strings.TrimSpace(req.Header.Get(r.header))); ip != nil {
		return ip.String()
	}
	return peer
}

// IsHTTPS reports whether the client connected over HTTPS, either to us directly or
// to a trusted proxy that says so in X-Forwarded-Proto (Cloudflare, nginx, ngrok all set it).
func (r *Resolver) IsHTTPS(req *http.Request) bool {
	if req.TLS != nil {
		return true
	}
	_, trusted := r.peer(req)
	return trusted && strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https")
}
