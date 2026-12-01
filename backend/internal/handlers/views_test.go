package handlers

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sharex/internal/models"
	"sharex/internal/testutil"
	"sharex/internal/utils"
)

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	cfg := testutil.Config(t)
	return NewHandler(cfg, testutil.DB(t, cfg), testutil.Logger(t, cfg))
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQueueViewDedupesAndSweeps(t *testing.T) {
	// no worker: this test is only about the dedupe map
	h := &Handler{config: testutil.Config(t), views: make(chan viewJob, 10), seen: map[string]time.Time{}}
	h.logger = testutil.Logger(t, h.config)
	// fill the dedupe map past its sweep threshold with entries that are already expired
	h.seenMu.Lock()
	for i := 0; i < 10001; i++ {
		h.seen[fmt.Sprintf("0|10.0.%d.%d", i/256, i%256)] = time.Now().Add(-time.Hour)
	}
	h.seenMu.Unlock()

	h.queueView(1, "203.0.113.1", "ua")
	h.seenMu.Lock()
	n := len(h.seen)
	h.seenMu.Unlock()
	if n != 1 {
		t.Errorf("expired entries not swept: %d left", n)
	}
	h.queueView(1, "203.0.113.1", "ua") // same viewer again within 30 minutes: not queued twice
	if len(h.views) != 1 {
		t.Errorf("repeat view queued: %d jobs", len(h.views))
	}
}

func TestQueueFullDropsViews(t *testing.T) {
	h := &Handler{config: testutil.Config(t), views: make(chan viewJob, 1), seen: map[string]time.Time{}}
	h.logger = testutil.Logger(t, h.config)
	h.queueView(1, "203.0.113.1", "ua") // fills the queue (no worker running)
	h.queueView(1, "203.0.113.2", "ua") // dropped, logged
	if !strings.Contains(testutil.ReadLogs(t, h.config), "View queue full") {
		t.Error("dropped view not logged")
	}
}

func TestRecordViewFailures(t *testing.T) {
	h := newTestHandler(t)
	h.config.App.EnableIPTracking = true
	utils.SetIPInfoLogger(nil) // makes the IPinfo lookup fail
	img := &models.Image{UUID: "aaaaaaaaaa", Filename: "a.png", Extension: "png", UploadedAt: time.Now()}
	h.db.CreateImage(img)

	h.recordView(viewJob{imageID: img.ID, ip: "8.8.8.8", userAgent: "ua"})
	views, _ := h.db.GetImageViews(img.ID)
	if len(views) != 1 || views[0].Country != "Unknown" || views[0].IP != "8.8.8.8" {
		t.Errorf("view after failed lookup: %+v", views)
	}

	h.db.Close()
	h.recordView(viewJob{imageID: img.ID, ip: "8.8.8.8", userAgent: "ua"})
	logs := testutil.ReadLogs(t, h.config)
	for _, want := range []string{"Failed to get IP info", "Failed to record view"} {
		if !strings.Contains(logs, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestExpireViewerIPs(t *testing.T) {
	h := newTestHandler(t)
	img := &models.Image{UUID: "aaaaaaaaaa", Filename: "a.png", Extension: "png", UploadedAt: time.Now()}
	h.db.CreateImage(img)
	h.db.AddImageView(img.ID, "1.2.3.4", "US", "ua")
	h.db.Exec(`UPDATE image_views SET viewed_at = ?`, time.Now().AddDate(0, 0, -100))

	h.expireViewerIPs(30)
	views, _ := h.db.GetImageViews(img.ID)
	if views[0].IP != "" {
		t.Errorf("IP not expired: %q", views[0].IP)
	}
	h.db.Close()
	h.expireViewerIPs(30)
	logs := testutil.ReadLogs(t, h.config)
	if !strings.Contains(logs, "Expired viewer IPs") || !strings.Contains(logs, "Failed to expire viewer IPs") {
		t.Error("expiry results not logged")
	}
}

func TestRetentionJobStartsWithHandler(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.App.IPRetentionDays = 30
	db := testutil.DB(t, cfg)
	img := &models.Image{UUID: "bbbbbbbbbb", Filename: "b.png", Extension: "png", UploadedAt: time.Now()}
	db.CreateImage(img)
	db.AddImageView(img.ID, "1.2.3.4", "US", "ua")
	db.Exec(`UPDATE image_views SET viewed_at = ?`, time.Now().AddDate(0, 0, -100))
	NewHandler(cfg, db, testutil.Logger(t, cfg))
	waitFor(t, "IP expiry on startup", func() bool {
		v, _ := db.GetImageViews(img.ID)
		return len(v) == 1 && v[0].IP == ""
	})
}
