package server

import (
	"net/http"

	"sharex/internal/config"
	"sharex/internal/handlers"
	"sharex/internal/middleware"
	"sharex/internal/storage"
	"sharex/internal/utils"
)

// New wires every route and the middleware chain. Kept out of main so tests can drive the full stack.
func New(cfg *config.Config, db *storage.DB, logger *utils.Logger, rateLimiter *middleware.RateLimiter) http.Handler {
	handler := handlers.NewHandler(cfg, db, logger)
	mux := http.NewServeMux()

	// Public routes (no auth required)
	mux.HandleFunc("/api/login", handler.Login)
	mux.HandleFunc("/api/verify", handler.VerifyToken)
	mux.HandleFunc("/api/refresh", handler.RefreshToken)
	mux.HandleFunc("/api/upload", handler.Upload)

	// Auth required routes
	mux.HandleFunc("/api/logout", handler.Logout)
	mux.HandleFunc("/api/delete/", handler.DeleteImage)
	mux.HandleFunc("/api/list", handler.ListImages)
	mux.HandleFunc("/api/stats/", handler.GetImageStats)
	mux.HandleFunc("/api/privacy/", handler.TogglePrivacy)
	mux.HandleFunc("/api/stats/disk-usage", handler.GetDiskUsage)
	mux.HandleFunc("/api/stats/views", handler.GetViewsData)
	mux.HandleFunc("/api/stats/country-views", handler.GetCountryViews)
	mux.HandleFunc("/api/stats/recent-views", handler.GetRecentViews)
	mux.HandleFunc("/api/stats/dashboard", handler.GetDashboardStats)
	mux.HandleFunc("/api/proxy/", handler.ServeProxyImage)
	mux.HandleFunc("/api/config", handler.GetConfig)

	// Public download links for files browsers can't display (and any upload as a download)
	mux.HandleFunc("/file/", handler.ServeDownload)

	// Frontend routes (must be last)
	mux.HandleFunc("/", handler.ServeFrontend)

	// Apply middleware in order
	var h http.Handler = mux
	h = middleware.LoggingMiddleware(cfg, logger)(h)
	h = rateLimiter.RateLimitMiddleware()(h)
	h = middleware.CORSMiddleware(cfg)(h)
	h = middleware.CSRFMiddleware(cfg)(h)
	h = middleware.AuthMiddleware(cfg, db)(h)
	return h
}
