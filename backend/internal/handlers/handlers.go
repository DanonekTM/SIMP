package handlers

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sharex/internal/config"
	"sharex/internal/filetypes"
	"sharex/internal/middleware"
	"sharex/internal/models"
	"sharex/internal/storage"
	"sharex/internal/utils"
)

type Handler struct {
	config *config.Config
	db     *storage.DB
	logger *utils.Logger

	// background view recording, see views.go
	views  chan viewJob
	seenMu sync.Mutex
	seen   map[string]time.Time
}

func NewHandler(cfg *config.Config, db *storage.DB, logger *utils.Logger) *Handler {
	h := &Handler{
		config: cfg,
		db:     db,
		logger: logger,
	}
	h.startViewRecorder()
	return h
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.logger.Warn("Invalid login request", map[string]interface{}{
			"error": err.Error(),
		})
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	user, err := h.db.GetUser(req.Username)
	if err != nil {
		h.logger.Error("Failed to get user", map[string]interface{}{
			"error":    err.Error(),
			"username": req.Username,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if user == nil || !h.db.CheckPassword(user, req.Password) {
		h.logger.Warn("Invalid login attempt", map[string]interface{}{
			"username": req.Username,
		})
		http.Error(w, "Invalid credentials", http.StatusUnauthorized)
		return
	}

	// Generate token pair
	accessToken, refreshToken := utils.GenerateTokenPair(user.Username, user.TokenVersion, h.config.App.JWTSecret)

	// Set secure cookies
	utils.SetTokenCookies(w, accessToken, refreshToken, middleware.SecureCookies(h.config, r))

	// Generate CSRF token
	csrfToken := middleware.GenerateCSRFToken()
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    csrfToken,
		Path:     "/",
		HttpOnly: false, // Needs to be accessible by JavaScript
		Secure:   middleware.SecureCookies(h.config, r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int((24 * time.Hour).Seconds()),
	})

	// Set upload key cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "upload_key",
		Value:    h.config.App.UploadKey,
		Path:     "/",
		HttpOnly: true,
		Secure:   middleware.SecureCookies(h.config, r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int((24 * time.Hour).Seconds()),
	})

	h.logger.Info("User logged in successfully", map[string]interface{}{
		"username": user.Username,
	})

	// Set content type header
	w.Header().Set("Content-Type", "application/json")

	// Return only necessary information
	json.NewEncoder(w).Encode(models.LoginResponse{
		Username: user.Username,
	})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Bump the token version so every JWT issued so far (this browser and any stolen copy) stops working
	if err := h.db.RevokeSessions(middleware.Username(r)); err != nil {
		h.logger.Error("Failed to revoke sessions", map[string]interface{}{"error": err.Error()})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Clear all auth cookies with proper attributes
	utils.ClearTokenCookies(w, middleware.SecureCookies(h.config, r))
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    "",
		Path:     "/",
		HttpOnly: false,
		Secure:   middleware.SecureCookies(h.config, r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})

	// Clear upload key cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "upload_key",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   middleware.SecureCookies(h.config, r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"message": "Logged out successfully",
	})
}

func (h *Handler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	claims, err := middleware.RefreshSession(w, r, h.db, h.config)
	if err != nil {
		http.Error(w, "Invalid refresh token", http.StatusUnauthorized)
		return
	}

	// Generate new CSRF token
	csrfToken := middleware.GenerateCSRFToken()
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    csrfToken,
		Path:     "/",
		HttpOnly: false, // Needs to be accessible by JavaScript
		Secure:   middleware.SecureCookies(h.config, r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int((24 * time.Hour).Seconds()),
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"username": claims.Username,
	})
}

func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.logger.Warn("Invalid method for upload", map[string]interface{}{
			"method": r.Method,
		})
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Check file size
	maxFileSize, err := h.config.GetMaxFileSize()
	if err != nil {
		h.logger.Error("Failed to parse max file size", map[string]interface{}{
			"error": err.Error(),
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	// Cap the whole request so oversized bodies are rejected before being buffered/spooled to disk
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "File too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Invalid multipart form", http.StatusBadRequest)
		}
		return
	}

	// Check upload key from both cookie and form value
	uploadKeyCookie, cookieErr := r.Cookie("upload_key")
	formKey := strings.TrimSpace(r.FormValue("key"))
	expectedKey := strings.TrimSpace(strings.Trim(h.config.App.UploadKey, `"'`))

	validCookie := cookieErr == nil && secureEqual(uploadKeyCookie.Value, expectedKey)
	validFormKey := secureEqual(formKey, expectedKey)

	if expectedKey == "" || (!validCookie && !validFormKey) {
		h.logger.Warn("Invalid upload key", map[string]interface{}{
			"has_form_key": formKey != "",
			"has_cookie":   cookieErr == nil,
			"ip":           h.config.ClientIP().IP(r),
		})
		http.Error(w, "Invalid upload key", http.StatusUnauthorized)
		return
	}

	// Try to get file from either "file" or "img" field
	var file multipart.File
	var header *multipart.FileHeader

	// Try "img" first (ShareX uses this)
	file, header, err = r.FormFile("img")
	if err != nil {
		// If "img" fails, try "file"
		file, header, err = r.FormFile("file")
		if err != nil {
			h.logger.Warn("Failed to get file from request", map[string]interface{}{
				"error": err.Error(),
			})
			http.Error(w, "Failed to get file", http.StatusBadRequest)
			return
		}
	}
	defer file.Close()

	if header.Size > maxFileSize {
		h.logger.Warn("File too large", map[string]interface{}{
			"size":     header.Size,
			"max_size": maxFileSize,
			"filename": header.Filename,
		})
		http.Error(w, "File too large", http.StatusBadRequest)
		return
	}

	// Check total storage size
	maxStorage, err := h.config.GetMaxStorage()
	if err != nil {
		h.logger.Error("Failed to parse max storage size", map[string]interface{}{
			"error": err.Error(),
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Current storage usage from the DB instead of walking the whole storage tree on every upload
	currentStorageSize, err := h.db.GetStorageUsed()
	if err != nil {
		h.logger.Error("Failed to calculate storage usage", map[string]interface{}{
			"error": err.Error(),
			"path":  h.config.Storage.BasePath,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Check if adding the new file would exceed the maximum storage
	// Skip check if maxStorage is -1 (FULL)
	if maxStorage != -1 && currentStorageSize+header.Size > maxStorage {
		h.logger.Warn("Storage limit exceeded", map[string]interface{}{
			"current_usage": currentStorageSize,
			"file_size":     header.Size,
			"max_storage":   maxStorage,
		})
		http.Error(w, "Maximum storage limit reached", http.StatusBadRequest)
		return
	}

	// Check file extension
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(header.Filename), "."))
	if !h.config.ExtensionAllowed(ext) {
		h.logger.Warn("File type not allowed", map[string]interface{}{
			"extension": ext,
			"filename":  header.Filename,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": fmt.Sprintf("File type '.%s' not allowed. Allowed types: %s", ext, strings.Join(h.config.Storage.AllowedExtensions, ", ")),
		})
		return
	}

	// The extension is client-controlled; make sure the bytes really are that type
	// (custom types from allowed_extensions have no signature and are always downloads)
	fileType := filetypes.Lookup(ext)
	head := make([]byte, filetypes.SniffLen)
	n, _ := io.ReadFull(file, head)
	if !fileType.Match(head[:n]) {
		http.Error(w, fmt.Sprintf("File content is not a valid .%s file", ext), http.StatusBadRequest)
		return
	}

	// Always a random slug. Uploaders used to be able to pick it by naming the file in the
	// UUID format, which let them claim or guess URLs.
	uuid := utils.GenerateFormattedUUID(h.config.App.UUIDFormat)

	now := time.Now()
	path := filepath.Join(
		h.config.Storage.BasePath,
		fmt.Sprintf("%d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
		fmt.Sprintf("%s.%s", uuid, ext),
	)

	// the bytes already read for the content check come first, then the rest of the upload
	if err := saveFile(path, io.MultiReader(bytes.NewReader(head[:n]), file)); err != nil {
		h.logger.Error("Failed to save upload", map[string]interface{}{
			"error": err.Error(),
			"path":  path,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Create image record
	image := &models.Image{
		UUID:       uuid,
		Filename:   header.Filename,
		Extension:  ext,
		Size:       header.Size,
		UploadedAt: now,
		IsPrivate:  false,
		PrivateKey: "",
	}

	if err := h.db.CreateImage(image); err != nil {
		os.Remove(path) // don't leave an orphan file that counts toward disk usage
		h.logger.Error("Failed to create image record", map[string]interface{}{
			"error": err.Error(),
			"uuid":  uuid,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Return the full image object (format date)
	type jsonResponseImage struct { // Use temporary struct for date formatting
		ID         int64  `json:"id"`
		UUID       string `json:"uuid"`
		Filename   string `json:"filename"`
		Extension  string `json:"extension"`
		Size       int64  `json:"size"`
		UploadedAt string `json:"uploadedAt"` // String format
		IsPrivate  bool   `json:"isPrivate"`
		PrivateKey string `json:"privateKey,omitempty"`
		Views      int64  `json:"views"`
		Kind       string `json:"kind"`
		URL        string `json:"url"`
		FullLink   string `json:"full_link,omitempty"` // Full URL including domain
	}

	baseURL := imageURL(image)
	responseImage := jsonResponseImage{
		ID:         image.ID,
		UUID:       image.UUID,
		Filename:   image.Filename,
		Extension:  image.Extension,
		Size:       image.Size,
		UploadedAt: image.UploadedAt.UTC().Format(time.RFC3339), // Format date
		IsPrivate:  image.IsPrivate,
		PrivateKey: image.PrivateKey,
		Views:      image.Views, // Should be 0 initially
		Kind:       string(fileType.Kind),
		URL:        baseURL,
		FullLink:   fmt.Sprintf("%s://%s%s", h.scheme(r), h.config.App.Domain, baseURL),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(responseImage)
}

func (h *Handler) DeleteImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get image ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/delete/")
	id, err := strconv.ParseInt(path, 10, 64)
	if err != nil {
		http.Error(w, "Invalid image ID", http.StatusBadRequest)
		return
	}

	// Get image from database
	image, err := h.db.GetImageByID(id)
	if err != nil {
		h.logger.Error("Failed to get image", map[string]interface{}{
			"error": err.Error(),
			"id":    id,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if image == nil {
		http.Error(w, "Image not found", http.StatusNotFound)
		return
	}

	// Get file path
	filePath := filepath.Join(
		h.config.Storage.BasePath,
		fmt.Sprintf("%d", image.UploadedAt.Year()),
		fmt.Sprintf("%02d", image.UploadedAt.Month()),
		fmt.Sprintf("%02d", image.UploadedAt.Day()),
		fmt.Sprintf("%s.%s", image.UUID, image.Extension),
	)

	// Delete file (an already-missing file must not block removing the DB record)
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		h.logger.Error("Failed to delete file", map[string]interface{}{
			"error": err.Error(),
			"path":  filePath,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Delete from database
	if err := h.db.DeleteImageByID(id); err != nil {
		h.logger.Error("Failed to delete image record", map[string]interface{}{
			"error": err.Error(),
			"uuid":  image.UUID,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": "Image deleted successfully",
	})
}

func (h *Handler) serveStaticFile(w http.ResponseWriter, filename string, status int) {
	filePath := filepath.Join("frontend", "static", filename)
	content, err := os.ReadFile(filePath)
	if err != nil {
		h.logger.Error("Failed to read static file", map[string]interface{}{
			"error":    err.Error(),
			"filename": filename,
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// only index.html and 404.html are served through here
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	w.WriteHeader(status)
	w.Write(content)
}

var (
	adminStaticFiles = []string{
		"/admin/favicon.ico",
		"/admin/apple-touch-icon.png",
		"/admin/android-chrome-512x512.png",
		"/admin/android-chrome-192x192.png",
		"/admin/site.webmanifest",
	}
	staticFiles = []string{
		"/favicon.ico",
		"/apple-touch-icon.png",
		"/logo.svg",
		"/theme.js",
	}
)

func (h *Handler) tryServeFile(w http.ResponseWriter, r *http.Request, basePath string, stripPrefix string) bool {
	filePath := filepath.Join(basePath, strings.TrimPrefix(r.URL.Path, stripPrefix))
	if _, err := os.Stat(filePath); err == nil {
		http.ServeFile(w, r, filePath)
		return true
	}
	return false
}

func (h *Handler) ServeFrontend(w http.ResponseWriter, r *http.Request) {
	// Set security headers
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-XSS-Protection", "1; mode=block")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	// No inline or eval'd scripts anywhere (the static pages load /theme.js). Styles stay
	// 'unsafe-inline': React components and recharts set style attributes.
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")

	// Cross-origin API access is handled by CORSMiddleware; pages need no CORS headers.
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Try serving admin static files
	if contains(adminStaticFiles, r.URL.Path) && h.tryServeFile(w, r, "frontend/dist", "/admin/") {
		return
	}

	// Try serving regular static files
	if contains(staticFiles, r.URL.Path) && h.tryServeFile(w, r, "frontend/static", "/") {
		return
	}

	// Check if the request is for an image
	if filepath.Ext(r.URL.Path) != "" && !strings.HasPrefix(r.URL.Path, "/assets/") && !strings.HasPrefix(r.URL.Path, "/admin/assets/") {
		// Create a new request with the same URL and query parameters
		imageReq := &http.Request{
			Method:     "GET",
			URL:        r.URL,
			Header:     r.Header,
			RemoteAddr: r.RemoteAddr,
		}
		h.ServeImage(w, imageReq)
		return
	}

	// For /admin and its assets, serve from frontend/dist
	if r.URL.Path == "/admin" || r.URL.Path == "/admin/" || strings.HasPrefix(r.URL.Path, "/admin/") || strings.HasPrefix(r.URL.Path, "/assets/") {
		// Get the file path
		filePath := r.URL.Path
		if strings.HasPrefix(filePath, "/admin") {
			filePath = strings.TrimPrefix(filePath, "/admin")
			if filePath == "" || filePath == "/" {
				filePath = "/index.html"
			}
		}

		// Remove leading slash for file path
		filePath = strings.TrimPrefix(filePath, "/")

		// Check if the file exists
		fullPath := filepath.Join("frontend/dist", filePath)
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			// If file doesn't exist and it's under /admin/, serve index.html
			if strings.HasPrefix(r.URL.Path, "/admin") {
				http.ServeFile(w, r, filepath.Join("frontend/dist", "index.html"))
				return
			}
			// Otherwise return 404
			h.serveStaticFile(w, "404.html", http.StatusNotFound)
			return
		}

		// Set appropriate content type
		if strings.HasSuffix(filePath, ".js") {
			w.Header().Set("Content-Type", "application/javascript")
		} else if strings.HasSuffix(filePath, ".css") {
			w.Header().Set("Content-Type", "text/css")
		} else if strings.HasSuffix(filePath, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml")
		}

		// Serve the file directly
		http.ServeFile(w, r, fullPath)
		return
	}

	// Serve index.html for root path
	if r.URL.Path == "/" {
		h.serveStaticFile(w, "index.html", http.StatusOK)
		return
	}

	// Serve 404.html for non-existent paths
	h.serveStaticFile(w, "404.html", http.StatusNotFound)
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func (h *Handler) GetDashboardStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	totalImages, privateImages, totalViews, err := h.db.GetDashboardStats()
	if err != nil {
		h.logger.Error("Failed to get dashboard stats", map[string]interface{}{
			"error": err.Error(),
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"total_images":   totalImages,
		"private_images": privateImages,
		"total_views":    totalViews,
	})
}

func (h *Handler) ListImages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Set content type
	w.Header().Set("Content-Type", "application/json")

	// Get query parameters
	imageType := r.URL.Query().Get("type")
	dateFrom := r.URL.Query().Get("from")
	dateTo := r.URL.Query().Get("to")

	// Get images from database
	all, err := h.db.ListImages(dateFrom, dateTo)
	if err != nil {
		h.logger.Error("Failed to list images: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Add URL field to each image and format the date
	type ImageWithURL struct {
		ID         int64  `json:"id"`
		UUID       string `json:"uuid"`
		Filename   string `json:"filename"`
		Extension  string `json:"extension"`
		Size       int64  `json:"size"`
		UploadedAt string `json:"uploadedAt"`
		IsPrivate  bool   `json:"isPrivate"`
		PrivateKey string `json:"privateKey,omitempty"`
		Views      int64  `json:"views"`
		Kind       string `json:"kind"`
		URL        string `json:"url"`
	}

	var images []models.Image
	for _, img := range all {
		if matchesType(img.Extension, imageType) {
			images = append(images, img)
		}
	}

	imagesWithURL := make([]ImageWithURL, len(images))
	for i, img := range images {
		// Format the date to ISO 8601 without timezone
		formattedDate := img.UploadedAt.Format("2006-01-02T15:04:05")

		url := imageURL(&img)

		imagesWithURL[i] = ImageWithURL{
			ID:         img.ID,
			UUID:       img.UUID,
			Filename:   img.Filename,
			Extension:  img.Extension,
			Size:       img.Size,
			UploadedAt: formattedDate,
			IsPrivate:  img.IsPrivate,
			PrivateKey: img.PrivateKey,
			Views:      img.Views,
			Kind:       string(filetypes.Lookup(img.Extension).Kind),
			URL:        url,
		}
	}

	// Return response
	json.NewEncoder(w).Encode(map[string]interface{}{
		"images": imagesWithURL,
	})
}

func (h *Handler) GetImageStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/stats/")
	if path == "" || strings.Contains(path, "/") {
		http.Error(w, "Invalid image identifier", http.StatusBadRequest)
		return
	}

	// Parse ID from path
	id, err := strconv.ParseInt(path, 10, 64)
	if err != nil {
		http.Error(w, "Invalid image ID", http.StatusBadRequest)
		return
	}

	// Get image from database
	image, err := h.db.GetImageByID(id)
	if err != nil {
		h.logger.Error("Failed to get image: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if image == nil {
		http.Error(w, "Image not found", http.StatusNotFound)
		return
	}

	viewsData, err := h.db.GetImageViews(image.ID)
	if err != nil {
		h.logger.Error("Failed to get image views: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Define temporary structs for JSON response with string dates
	type jsonImageView struct {
		ID          int64  `json:"id"`
		ImageID     int64  `json:"image_id"`
		IP          string `json:"ip"`
		Country     string `json:"country_name"`
		CountryCode string `json:"country_code"`
		UserAgent   string `json:"user_agent"`
		ViewedAt    string `json:"viewed_at"`
	}
	type jsonImage struct {
		ID         int64  `json:"id"`
		UUID       string `json:"uuid"`
		Filename   string `json:"filename"`
		Extension  string `json:"extension"`
		Size       int64  `json:"size"`
		UploadedAt string `json:"uploadedAt"`
		IsPrivate  bool   `json:"isPrivate"`
		PrivateKey string `json:"privateKey,omitempty"`
		Views      int64  `json:"views"`
		Kind       string `json:"kind"`
		URL        string `json:"url"`
	}

	// Format views with string dates
	formattedViews := make([]jsonImageView, len(viewsData))
	for i, v := range viewsData {
		countryCode, countryName := country(v.Country)

		formattedViews[i] = jsonImageView{
			ID:          v.ID,
			ImageID:     v.ImageID,
			IP:          v.IP,
			Country:     countryName,
			CountryCode: strings.ToUpper(countryCode),
			UserAgent:   v.UserAgent,
			ViewedAt:    v.ViewedAt.UTC().Format(time.RFC3339),
		}
	}

	// Prepare image data with string date
	formattedImage := jsonImage{
		ID:         image.ID,
		UUID:       image.UUID,
		Filename:   image.Filename,
		Extension:  image.Extension,
		Size:       image.Size,
		UploadedAt: image.UploadedAt.UTC().Format(time.RFC3339),
		IsPrivate:  image.IsPrivate,
		PrivateKey: image.PrivateKey,
		Views:      image.Views,
		Kind:       string(filetypes.Lookup(image.Extension).Kind),
		URL:        imageURL(image),
	}

	// Encode the response with formatted data
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"image": formattedImage,
		"views": formattedViews,
	})
}

func (h *Handler) TogglePrivacy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get image ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/privacy/")
	id, err := strconv.ParseInt(path, 10, 64)
	if err != nil {
		http.Error(w, "Invalid image ID", http.StatusBadRequest)
		return
	}

	// Get image from database
	image, err := h.db.GetImageByID(id)
	if err != nil {
		h.logger.Error("Failed to get image: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if image == nil {
		http.Error(w, "Image not found", http.StatusNotFound)
		return
	}

	// Parse request body
	var req struct {
		IsPrivate bool `json:"isPrivate"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Update privacy status
	image.IsPrivate = req.IsPrivate

	// Private images get a random, unguessable access key (previously a user-typed password)
	image.PrivateKey = ""
	if req.IsPrivate {
		image.PrivateKey = utils.GeneratePrivateKey()
	}

	// Update in database
	if err := h.db.UpdateImage(image); err != nil {
		h.logger.Error("Failed to update image: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Return updated image with proper JSON formatting
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":         image.ID,
		"uuid":       image.UUID,
		"filename":   image.Filename,
		"extension":  image.Extension,
		"size":       image.Size,
		"uploadedAt": image.UploadedAt.UTC().Format(time.RFC3339),
		"isPrivate":  image.IsPrivate,
		"privateKey": image.PrivateKey,
		"views":      image.Views,
		"kind":       string(filetypes.Lookup(image.Extension).Kind),
		"url":        imageURL(image),
	})
}

func (h *Handler) VerifyToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	claims, err := middleware.CheckToken(h.db, h.config, utils.GetTokenFromCookie(r, "access_token"), utils.AccessToken)
	if err != nil {
		// Access token missing, expired or revoked: fall back to the refresh token
		if claims, err = middleware.RefreshSession(w, r, h.db, h.config); err != nil {
			http.Error(w, "Not authenticated", http.StatusUnauthorized)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"username": claims.Username,
	})
}

func (h *Handler) GetDiskUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, `{"error": "Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	// Calculate application storage usage
	appStorageSize, err := h.db.GetStorageUsed()
	if err != nil {
		h.logger.Error("Failed to calculate application storage usage", map[string]interface{}{
			"error": err.Error(),
			"path":  h.config.Storage.BasePath,
		})
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Internal server error",
		})
		return
	}

	// Convert to GB for the frontend
	const GB = 1024 * 1024 * 1024
	appStorageGB := float64(appStorageSize) / GB

	if h.config.IsFullStorageAllowed() {
		// If FULL storage is enabled, show system disk usage
		var total, free uint64
		if err := utils.GetDiskUsage(h.config.Storage.BasePath, &total, &free); err != nil {
			h.logger.Error("Failed to get disk usage", map[string]interface{}{
				"error": err.Error(),
				"path":  h.config.Storage.BasePath,
			})
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "Internal server error",
			})
			return
		}

		used := total - free
		percentage := float64(used) / float64(total) * 100
		totalGB := float64(total) / GB
		usedGB := float64(used) / GB

		json.NewEncoder(w).Encode(map[string]interface{}{
			"total":      totalGB,
			"used":       usedGB,
			"percentage": percentage,
		})
	} else {
		// If specific storage limit is set, show usage against that limit
		maxStorage, err := h.config.GetMaxStorage()
		if err != nil {
			h.logger.Error("Failed to parse max storage size", map[string]interface{}{
				"error": err.Error(),
			})
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "Internal server error",
			})
			return
		}

		maxStorageGB := float64(maxStorage) / GB
		percentage := float64(appStorageSize) / float64(maxStorage) * 100

		json.NewEncoder(w).Encode(map[string]interface{}{
			"total":      maxStorageGB,
			"used":       appStorageGB,
			"percentage": percentage,
		})
	}
}

func (h *Handler) GetViewsData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get views for the last 30 days
	views := make([]models.ViewsData, 30)
	now := time.Now()

	counts, err := h.db.GetViewsSince(now.AddDate(0, 0, -30).Format("2006-01-02"))
	if err != nil {
		h.logger.Error("Failed to get views data", map[string]interface{}{
			"error": err.Error(),
		})
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	for i := 29; i >= 0; i-- {
		dateStr := now.AddDate(0, 0, -i).Format("2006-01-02")
		views[29-i] = models.ViewsData{
			Date:  dateStr,
			Views: counts[dateStr],
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(views)
}

func (h *Handler) GetCountryViews(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, `{"error": "Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	countryViews, err := h.db.GetCountryViews()
	if err != nil {
		h.logger.Error("Failed to get country views", map[string]interface{}{
			"error": err.Error(),
		})
		json.NewEncoder(w).Encode([]map[string]interface{}{})
		return
	}

	// Format response to match frontend type
	response := make([]map[string]interface{}, len(countryViews))
	for i, cv := range countryViews {
		// Previously "code" was always empty, so every country showed as Unknown
		code, name := country(cv.Country)
		response[i] = map[string]interface{}{
			"country":    name,
			"code":       code,
			"views":      cv.Views,
			"percentage": cv.Percentage,
		}
	}

	json.NewEncoder(w).Encode(response)
}

func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"enable_ip_tracking": h.config.App.EnableIPTracking,
		"max_file_size":      h.config.App.MaxFileSize,
		"allowed_extensions": h.config.Storage.AllowedExtensions,
	})
}

func (h *Handler) GetRecentViews(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, `{"error": "Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	views, err := h.db.GetAllRecentViews()
	if err != nil {
		h.logger.Error("Failed to get recent views", map[string]interface{}{
			"error": err.Error(),
		})
		json.NewEncoder(w).Encode(map[string]interface{}{
			"views": []struct{}{},
		})
		return
	}

	// Format views with string dates
	formattedViews := make([]map[string]interface{}, len(views))
	for i, v := range views {
		countryCode, countryName := country(v.Country)

		formattedViews[i] = map[string]interface{}{
			"id":           v.ID,
			"imageId":      v.ImageID,
			"imageUuid":    v.ImageUUID,
			"ip":           v.IP,
			"country":      v.Country,
			"country_name": countryName,
			"country_code": strings.ToUpper(countryCode),
			"userAgent":    v.UserAgent,
			"viewedAt":     v.ViewedAt.UTC().Format(time.RFC3339),
		}
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"views": formattedViews,
	})
}

func secureEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// imageURL is the public link; private images carry their access key, base64-encoded.
// Files browsers can't display are only served as downloads under /file/.
func imageURL(img *models.Image) string {
	u := fmt.Sprintf("/%s.%s", img.UUID, img.Extension)
	if filetypes.Lookup(img.Extension).Kind == filetypes.File {
		u = "/file" + u
	}
	if img.IsPrivate && img.PrivateKey != "" {
		u += "?key=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(img.PrivateKey)))
	}
	return u
}

func validPrivateKey(key, stored string) bool {
	if key == "" || stored == "" {
		return false
	}
	// Older links were not URL-escaped, so a '+' in the base64 arrives as a space
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(key, " ", "+"))
	return err == nil && secureEqual(string(decoded), stored)
}

func (h *Handler) scheme(r *http.Request) string {
	if middleware.SecureCookies(h.config, r) {
		return "https"
	}
	return "http"
}

// saveFile writes src to path, creating the date directories. Close is checked too: a failed
// final flush would otherwise leave a truncated file behind a successful-looking upload.
func saveFile(path string, src io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	dst, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}
