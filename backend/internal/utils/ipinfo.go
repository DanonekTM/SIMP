package utils

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type IPInfoResponse struct {
	IP       string `json:"ip"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Country  string `json:"country"`
	Loc      string `json:"loc"`
	Org      string `json:"org"`
	Timezone string `json:"timezone"`
}

var (
	ipInfoRateLimit = time.Second / 2 // 2 requests per second
	lastRequest     time.Time
	rateLimitMutex  sync.Mutex
	logger          *Logger
	ipInfoClient    = &http.Client{Timeout: 5 * time.Second}
	ipInfoBaseURL   = "https://ipinfo.io" // overridden in tests
)

// SetLogger sets the logger instance for IP info functions
func SetIPInfoLogger(l *Logger) {
	logger = l
}

// GetIPInfo looks up the country of ip (already resolved by clientip, so proxy headers are trusted correctly).
func GetIPInfo(ip, token string) (*IPInfoResponse, error) {
	if logger == nil {
		return nil, fmt.Errorf("logger not initialized")
	}

	// Rate limiting
	rateLimitMutex.Lock()
	now := time.Now()
	if now.Sub(lastRequest) < ipInfoRateLimit {
		time.Sleep(ipInfoRateLimit - now.Sub(lastRequest))
	}
	lastRequest = time.Now()
	rateLimitMutex.Unlock()

	if ip == "" {
		return nil, fmt.Errorf("no client IP")
	}

	// Skip private IPs
	if IsPrivateIP(ip) {
		logger.Warn("Detected private IP address, skipping IPinfo lookup", map[string]interface{}{
			"ip": ip,
		})
		return &IPInfoResponse{
			IP:      ip,
			Country: "Unknown",
		}, nil
	}

	url := fmt.Sprintf("%s/%s?token=%s", ipInfoBaseURL, ip, token)
	resp, err := ipInfoClient.Get(url)
	if err != nil {
		logger.Error("Failed to get IP info from API", map[string]interface{}{
			"error": err.Error(),
			"ip":    ip,
		})
		return nil, fmt.Errorf("failed to get IP info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusTooManyRequests {
			logger.Error("IPinfo API rate limit exceeded", map[string]interface{}{
				"ip": ip,
			})
			return nil, fmt.Errorf("IPinfo API rate limit exceeded")
		}
		logger.Error("IPinfo API returned error status", map[string]interface{}{
			"status_code": resp.StatusCode,
			"ip":          ip,
		})
		return nil, fmt.Errorf("IPinfo API returned status code: %d", resp.StatusCode)
	}

	var ipInfo IPInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&ipInfo); err != nil {
		logger.Error("Failed to decode IP info response", map[string]interface{}{
			"error": err.Error(),
			"ip":    ip,
		})
		return nil, fmt.Errorf("failed to decode IP info response: %w", err)
	}

	logger.Info("Successfully retrieved IP info", map[string]interface{}{
		"ip":      ip,
		"country": ipInfo.Country,
	})

	return &ipInfo, nil
}
