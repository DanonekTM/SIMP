package middleware

import (
	"net/http"
	"time"

	"sharex/internal/config"
	"sharex/internal/utils"
)

// LoggingMiddleware creates a middleware that logs all incoming requests
func LoggingMiddleware(cfg *config.Config, logger *utils.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Create a custom response writer to capture the status code
			rw := &responseWriter{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
			}

			// Process the request
			next.ServeHTTP(rw, r)

			// Calculate request duration
			duration := time.Since(start)

			// Never log bodies (login passwords, uploads) or private image keys
			query := r.URL.Query()
			if query.Has("key") {
				query.Set("key", "[REDACTED]")
			}
			logger.Debug("Incoming request", map[string]interface{}{
				"method":     r.Method,
				"path":       r.URL.Path,
				"query":      query,
				"headers":    sanitizeHeaders(r.Header),
				"status":     rw.statusCode,
				"duration":   duration.String(),
				"remote_ip":  r.RemoteAddr,
				"user_agent": r.UserAgent(),
			})
		})
	}
}

// responseWriter is a custom response writer that captures the status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

// WriteHeader captures the status code before writing it
func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// sanitizeHeaders removes sensitive information from headers
func sanitizeHeaders(headers http.Header) map[string]string {
	sanitized := make(map[string]string)
	for key, values := range headers {
		if key == "Authorization" || key == "Cookie" {
			sanitized[key] = "[REDACTED]"
			continue
		}
		// Join multiple values with comma
		sanitized[key] = values[0]
	}
	return sanitized
}
