package middleware

import (
	"net/http"
	"strings"

	"sharex/internal/config"
)

func CORSMiddleware(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// If CORS is not enabled, just pass through
			if !cfg.CORS.Enabled {
				next.ServeHTTP(w, r)
				return
			}

			// Get origin from request
			origin := r.Header.Get("Origin")

			// Check if origin is allowed. Only explicitly listed origins get credentials (cookies):
			// reflecting any origin together with Allow-Credentials would let every website call
			// the API as the logged-in admin. "*" therefore allows anonymous requests only.
			allowed, wildcard := false, false
			for _, allowedOrigin := range cfg.CORS.AllowedOrigins {
				if allowedOrigin == origin {
					allowed = true
					break
				}
				if allowedOrigin == "*" {
					allowed, wildcard = true, true
				}
			}

			if allowed && origin != "" {
				if wildcard {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				} else {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Add("Vary", "Origin")
				}

				// Handle preflight requests
				if r.Method == http.MethodOptions {
					w.Header().Set("Access-Control-Allow-Methods", strings.Join(cfg.CORS.AllowedMethods, ", "))
					w.Header().Set("Access-Control-Allow-Headers", strings.Join(cfg.CORS.AllowedHeaders, ", "))
					w.Header().Set("Access-Control-Max-Age", "86400") // 24 hours
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}
