package handlers

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"sharex/internal/filetypes"
	"sharex/internal/models"
)

// uploadCSP is sent with every stored upload. SVGs can contain scripts, and custom types can be
// anything: opened directly they would run on our origin, next to the admin session. "sandbox"
// gives the document a unique origin with scripts disabled; images and video still display.
const uploadCSP = "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox"

func (h *Handler) filePath(img *models.Image) string {
	return filepath.Join(
		h.config.Storage.BasePath,
		fmt.Sprintf("%d", img.UploadedAt.Year()),
		fmt.Sprintf("%02d", img.UploadedAt.Month()),
		fmt.Sprintf("%02d", img.UploadedAt.Day()),
		fmt.Sprintf("%s.%s", img.UUID, img.Extension),
	)
}

// lookupUpload resolves "{uuid}.{ext}" to its record. nil when the path is malformed, unknown,
// or the extension doesn't match the stored one (so file paths are built from DB values only).
func (h *Handler) lookupUpload(name string) (*models.Image, error) {
	parts := strings.Split(name, ".")
	if len(parts) != 2 {
		return nil, nil
	}
	img, err := h.db.GetImage(parts[0])
	if err != nil {
		h.logger.Error("Failed to get image", map[string]interface{}{"error": err.Error(), "uuid": parts[0]})
		return nil, err
	}
	if img == nil || !strings.EqualFold(parts[1], img.Extension) {
		return nil, nil
	}
	return img, nil
}

// writeUpload sends a stored upload with its real Content-Type and the sandbox CSP.
// download=true adds Content-Disposition: attachment with the original filename.
func (h *Handler) writeUpload(w http.ResponseWriter, r *http.Request, img *models.Image, download bool) bool {
	path := h.filePath(img)
	if _, err := os.Stat(path); err != nil {
		return false
	}
	w.Header().Set("Content-Type", filetypes.Lookup(img.Extension).MIME)
	w.Header().Set("Content-Security-Policy", uploadCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if download {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": img.Filename}))
	}
	http.ServeFile(w, r, path)
	return true
}

// ServeImage serves /{uuid}.{ext}: images and videos inline. Files browsers can't display
// are redirected to their /file/ download link.
func (h *Handler) ServeImage(w http.ResponseWriter, r *http.Request) {
	h.servePublic(w, r, strings.TrimPrefix(r.URL.Path, "/"), false)
}

// ServeDownload serves /file/{uuid}.{ext}: any upload, always as a download.
func (h *Handler) ServeDownload(w http.ResponseWriter, r *http.Request) {
	h.servePublic(w, r, strings.TrimPrefix(r.URL.Path, "/file/"), true)
}

func (h *Handler) servePublic(w http.ResponseWriter, r *http.Request, name string, download bool) {
	img, _ := h.lookupUpload(name)
	if img == nil || (img.IsPrivate && !validPrivateKey(r.URL.Query().Get("key"), img.PrivateKey)) {
		h.serveStaticFile(w, "404.html", http.StatusNotFound)
		return
	}

	if !download && filetypes.Lookup(img.Extension).Kind == filetypes.File {
		target := "/file/" + name
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}

	if img.IsPrivate {
		w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	} else {
		// CDNs (Cloudflare) may keep a copy but must revalidate on every request, so making an
		// image private or deleting it takes effect immediately, and every view reaches us to be
		// counted. Revalidation is a cheap 304 thanks to Last-Modified from ServeFile.
		w.Header().Set("Cache-Control", "public, no-cache")
	}

	if !h.writeUpload(w, r, img, download) {
		w.Header().Del("Cache-Control")
		h.serveStaticFile(w, "404.html", http.StatusNotFound)
		return
	}

	// Record view if not from admin interface (in the background, see views.go)
	referer := r.Header.Get("Referer")
	if referer == "" || !strings.Contains(referer, "/admin") {
		h.queueView(img.ID, h.config.ClientIP().IP(r), r.UserAgent())
	}
}

// ServeProxyImage serves /api/proxy/{uuid}.{ext} to the logged-in admin (auth is checked by
// the middleware), including private uploads. Files are sent as downloads.
func (h *Handler) ServeProxyImage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/proxy/")
	if strings.Count(name, ".") != 1 {
		http.Error(w, "Invalid image path", http.StatusBadRequest)
		return
	}
	img, err := h.lookupUpload(name)
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	if img == nil {
		http.Error(w, "Image not found", http.StatusNotFound)
		return
	}
	// Image bytes behind a UUID never change, so the admin UI can cache them (private = browser only)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if !h.writeUpload(w, r, img, filetypes.Lookup(img.Extension).Kind == filetypes.File) {
		w.Header().Del("Cache-Control")
		http.Error(w, "Image not found", http.StatusNotFound)
	}
}

// matchesType implements the list filter: all, media (images+videos), image (non-GIF), gif,
// video, file, or an exact extension.
func matchesType(ext, typ string) bool {
	kind := filetypes.Lookup(ext).Kind
	switch typ {
	case "", "all":
		return true
	case "media":
		return kind != filetypes.File
	case "image":
		return kind == filetypes.Image && !strings.EqualFold(ext, "gif")
	case "video":
		return kind == filetypes.Video
	case "file":
		return kind == filetypes.File
	default:
		return strings.EqualFold(ext, typ)
	}
}
