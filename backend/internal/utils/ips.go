package utils

import (
	"net"
)

var privateCIDRs = []string{
	"0.0.0.0/8",          // "This" network
	"10.0.0.0/8",         // Private
	"100.64.0.0/10",      // Carrier-grade NAT
	"127.0.0.0/8",        // Loopback
	"169.254.0.0/16",     // Link-local
	"172.16.0.0/12",      // Private
	"192.0.0.0/24",       // IETF Protocol Assignments
	"192.0.2.0/24",       // TEST-NET-1
	"192.88.99.0/24",     // 6to4 Relay Anycast
	"192.168.0.0/16",     // Private
	"198.18.0.0/15",      // Benchmark testing
	"198.51.100.0/24",    // TEST-NET-2
	"203.0.113.0/24",     // TEST-NET-3
	"224.0.0.0/4",        // Multicast
	"240.0.0.0/4",        // Reserved for future use
	"255.255.255.255/32", // Broadcast
	"::1/128",            // IPv6 Loopback
	"fc00::/7",           // IPv6 Unique local address
	"fe80::/10",          // IPv6 Link-local
}

// privateNets is privateCIDRs parsed once (the list is constant, so parsing can't fail)
var privateNets = func() []*net.IPNet {
	nets := make([]*net.IPNet, len(privateCIDRs))
	for i, c := range privateCIDRs {
		_, nets[i], _ = net.ParseCIDR(c)
	}
	return nets
}()

// IsPrivateIP checks if an IP address is private or reserved
func IsPrivateIP(ipStr string) bool {
	// Handle special cases first
	if ipStr == "localhost" {
		return true
	}

	// Parse the IP address
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}

	for _, network := range privateNets {
		if network.Contains(ip) {
			return true
		}
	}

	return false
}
