package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"sharex/internal/config"
	"sharex/internal/utils"

	"github.com/redis/go-redis/v9"
)

// loginFallback protects /api/login when rate_limit is disabled and no "/api/login" route
// is configured: brute-forcing the admin password must never be unlimited.
var loginFallback = struct {
	Requests int
	Period   int64
}{10, 60}

type RateLimiter struct {
	client *redis.Client
	config *config.Config
	logger *utils.Logger
	ctx    context.Context
	memory *memoryCounter
}

func NewRateLimiter(cfg *config.Config, logger *utils.Logger) (*RateLimiter, error) {
	rl := &RateLimiter{config: cfg, logger: logger, ctx: context.Background(), memory: newMemoryCounter()}
	if !cfg.RateLimit.Enabled {
		logger.Info("Rate limiting is disabled (login is still limited in memory)", nil)
		return rl, nil
	}

	// Parse Redis URL
	redisURL := strings.TrimPrefix(cfg.RateLimit.RedisURL, "redis://")
	if redisURL == "" {
		redisURL = "localhost:6379"
	}

	logger.Info("Initializing Redis connection", map[string]interface{}{
		"url": redisURL,
	})

	client := redis.NewClient(&redis.Options{
		Addr:     redisURL,
		Password: "", // no password set
		DB:       0,  // use default DB
	})

	// Test connection with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		logger.Error("Failed to connect to Redis", map[string]interface{}{
			"error": err.Error(),
			"url":   redisURL,
		})
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	logger.Info("Successfully connected to Redis", map[string]interface{}{
		"url": redisURL,
	})
	rl.client = client
	return rl, nil
}

func (rl *RateLimiter) Close() error {
	if rl.client != nil {
		return rl.client.Close()
	}
	return nil
}

func (rl *RateLimiter) RateLimitMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route := r.URL.Path
			requests, period := rl.getRateConfig(route)

			if !rl.config.RateLimit.Enabled {
				if !strings.HasPrefix(route, "/api/login") {
					next.ServeHTTP(w, r)
					return
				}
				if _, configured := rl.config.RateLimit.Routes["/api/login"]; !configured {
					requests, period = loginFallback.Requests, loginFallback.Period
				}
			}

			// The trusted client IP (see internal/clientip): proxy headers only count when they
			// come from a configured proxy, so clients can't dodge limits with a fake header.
			clientIP := rl.config.ClientIP().IP(r)
			key := fmt.Sprintf("rate_limit:%s:%s", route, clientIP)

			if !rl.allow(key, requests, period) {
				rl.logger.Warn("Rate limit exceeded", map[string]interface{}{
					"route":  route,
					"ip":     clientIP,
					"limit":  requests,
					"period": period,
				})
				w.Header().Set("Retry-After", fmt.Sprint(period))
				http.Error(w, "Too many requests", http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// allow counts the request in Redis, or in memory when Redis is off or failing.
// (Falling back instead of letting everything through keeps login protected during a Redis outage.)
func (rl *RateLimiter) allow(key string, requests int, period int64) bool {
	window := time.Duration(period) * time.Second
	if rl.client != nil {
		count, err := rl.client.Incr(rl.ctx, key).Result()
		if err == nil && count == 1 {
			err = rl.client.Expire(rl.ctx, key, window).Err()
		}
		if err == nil {
			return count <= int64(requests)
		}
		rl.logger.Error("Rate limit check failed, using in-memory limiter", map[string]interface{}{
			"error": err.Error(),
		})
	}
	return rl.memory.incr(key, window) <= int64(requests)
}

func (rl *RateLimiter) getRateConfig(route string) (requests int, period int64) {
	// Longest configured prefix wins, so "/api/delete" also covers "/api/delete/123"
	best := ""
	for prefix, routeConfig := range rl.config.RateLimit.Routes {
		if strings.HasPrefix(route, prefix) && len(prefix) > len(best) {
			best = prefix
			requests, period = routeConfig.Requests, routeConfig.Period
		}
	}
	if best != "" {
		return requests, period
	}

	// Use default configuration
	return rl.config.RateLimit.DefaultRate.Requests, rl.config.RateLimit.DefaultRate.Period
}

// memoryCounter is a fixed-window counter for a single process (no Redis).
type memoryCounter struct {
	mu      sync.Mutex
	windows map[string]memoryWindow
}

type memoryWindow struct {
	count   int64
	expires time.Time
}

func newMemoryCounter() *memoryCounter {
	return &memoryCounter{windows: make(map[string]memoryWindow)}
}

func (m *memoryCounter) incr(key string, window time.Duration) int64 {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.windows) > 10000 {
		for k, w := range m.windows {
			if now.After(w.expires) {
				delete(m.windows, k)
			}
		}
	}
	w := m.windows[key]
	if now.After(w.expires) {
		w = memoryWindow{expires: now.Add(window)}
	}
	w.count++
	m.windows[key] = w
	return w.count
}
