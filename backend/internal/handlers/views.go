package handlers

import (
	"fmt"
	"time"

	"sharex/internal/utils"
)

const (
	// Views are written by one background worker; when this many are waiting, new views are
	// dropped instead of piling up goroutines behind the 2/s IPinfo limit.
	viewQueueSize = 1000
	// Repeat views of the same image from the same IP within this window count once, so
	// refreshing (or a script hammering a URL) can't inflate the stats.
	viewDedupWindow = 30 * time.Minute
)

type viewJob struct {
	imageID   int64
	ip        string
	userAgent string
}

func (h *Handler) startViewRecorder() {
	h.views = make(chan viewJob, viewQueueSize)
	h.seen = make(map[string]time.Time)
	go func() {
		for job := range h.views {
			h.recordView(job)
		}
	}()
	if days := h.config.App.IPRetentionDays; days > 0 {
		go func() {
			for {
				h.expireViewerIPs(days)
				time.Sleep(24 * time.Hour)
			}
		}()
	}
}

// queueView records a view in the background unless the same IP saw this image recently.
// The IP is only used in memory here; it is stored only when IP tracking is enabled.
func (h *Handler) queueView(imageID int64, ip, userAgent string) {
	key := fmt.Sprintf("%d|%s", imageID, ip)
	now := time.Now()

	h.seenMu.Lock()
	if last, ok := h.seen[key]; ok && now.Sub(last) < viewDedupWindow {
		h.seenMu.Unlock()
		return
	}
	h.seen[key] = now
	if len(h.seen) > 10000 {
		for k, t := range h.seen {
			if now.Sub(t) >= viewDedupWindow {
				delete(h.seen, k)
			}
		}
	}
	h.seenMu.Unlock()

	select {
	case h.views <- viewJob{imageID: imageID, ip: ip, userAgent: userAgent}:
	default:
		h.logger.Warn("View queue full, dropping view", map[string]interface{}{"image_id": imageID})
	}
}

func (h *Handler) recordView(job viewJob) {
	country, ip := "Unknown", "IP Tracking disabled"
	if h.config.App.EnableIPTracking {
		ip = job.ip
		info, err := utils.GetIPInfo(job.ip, h.config.App.IPInfoToken)
		if err != nil {
			h.logger.Error("Failed to get IP info", map[string]interface{}{
				"error": err.Error(),
				"ip":    job.ip,
			})
		} else {
			country = info.Country
		}
	}

	if err := h.db.AddImageView(job.imageID, ip, country, job.userAgent); err != nil {
		h.logger.Error("Failed to record view", map[string]interface{}{
			"error":    err.Error(),
			"image_id": job.imageID,
		})
	}
}

// expireViewerIPs blanks IPs older than the retention period (app.ip_retention_days).
func (h *Handler) expireViewerIPs(days int) {
	n, err := h.db.ExpireViewerIPs(time.Now().AddDate(0, 0, -days))
	if err != nil {
		h.logger.Error("Failed to expire viewer IPs", map[string]interface{}{"error": err.Error()})
		return
	}
	if n > 0 {
		h.logger.Info("Expired viewer IPs", map[string]interface{}{"views": n, "older_than_days": days})
	}
}
