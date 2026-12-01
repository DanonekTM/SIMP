package utils

import (
	"crypto/rand"
	"encoding/base64"
	"regexp"
	"strings"
)

// GenerateFormattedUUID returns a random 10-character alphanumeric ID matching format.
// (crypto/rand.Read never fails since Go 1.24, so there is no error to return.)
func GenerateFormattedUUID(format string) string {
	re := regexp.MustCompile(format)
	for {
		b := make([]byte, 32)
		rand.Read(b)
		uuid := strings.Map(func(r rune) rune {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, base64.URLEncoding.EncodeToString(b))[:10]
		if re.MatchString(uuid) {
			return uuid
		}
	}
}

// GeneratePrivateKey returns a random 128-bit, URL-safe access key for private images.
func GeneratePrivateKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
