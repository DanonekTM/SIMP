package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"sharex/internal/config"
	"sharex/internal/storage"
	"sharex/internal/utils"
)

type ctxKey struct{}

// Username returns the authenticated user set by AuthMiddleware ("" on public routes).
func Username(r *http.Request) string {
	u, _ := r.Context().Value(ctxKey{}).(string)
	return u
}

// SecureCookies reports whether cookies for this request must be Secure: always in
// production, and whenever the client is on HTTPS (directly or via a trusted proxy).
func SecureCookies(cfg *config.Config, r *http.Request) bool {
	return cfg.App.Environment == "production" || cfg.ClientIP().IsHTTPS(r)
}

var errSession = errors.New("invalid session")

// CheckToken validates a JWT of the wanted type and that it hasn't been revoked by logout.
func CheckToken(db *storage.DB, cfg *config.Config, token string, want utils.TokenType) (*utils.Claims, error) {
	if token == "" {
		return nil, errSession
	}
	claims, err := utils.ValidateToken(token, cfg.App.JWTSecret)
	if err != nil || claims.TokenType != want {
		return nil, errSession
	}
	user, err := db.GetUser(claims.Username)
	if err != nil {
		return nil, err
	}
	if user == nil || user.TokenVersion != claims.Version {
		return nil, errSession
	}
	return claims, nil
}

// RefreshSession issues a new token pair from a valid refresh token cookie.
func RefreshSession(w http.ResponseWriter, r *http.Request, db *storage.DB, cfg *config.Config) (*utils.Claims, error) {
	claims, err := CheckToken(db, cfg, utils.GetTokenFromCookie(r, "refresh_token"), utils.RefreshToken)
	if err != nil {
		return nil, err
	}
	access, refresh := utils.GenerateTokenPair(claims.Username, claims.Version, cfg.App.JWTSecret)
	utils.SetTokenCookies(w, access, refresh, SecureCookies(cfg, r))
	return claims, nil
}

// AuthMiddleware handles authentication for protected routes
func AuthMiddleware(cfg *config.Config, db *storage.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip auth for non-API routes (frontend routes)
			if !strings.HasPrefix(r.URL.Path, "/api/") {
				next.ServeHTTP(w, r)
				return
			}

			// Skip auth for public API routes
			if r.URL.Path == "/api/login" ||
				r.URL.Path == "/api/verify" ||
				r.URL.Path == "/api/refresh" ||
				r.URL.Path == "/api/upload" {
				next.ServeHTTP(w, r)
				return
			}

			claims, err := CheckToken(db, cfg, utils.GetTokenFromCookie(r, "access_token"), utils.AccessToken)
			if err != nil {
				// Access token missing, expired or revoked: try the refresh token
				if claims, err = RefreshSession(w, r, db, cfg); err != nil {
					utils.SendUnauthorized(w, "Not authenticated")
					return
				}
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, claims.Username)))
		})
	}
}
