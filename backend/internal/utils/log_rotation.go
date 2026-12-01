package utils

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type LogRotator struct {
	logDir       string
	maxLogSize   int64
	maxLogAge    int
	compressLogs bool
}

func NewLogRotator(logDir string, maxLogSize int64, maxLogAge int, compressLogs bool) *LogRotator {
	return &LogRotator{
		logDir:       logDir,
		maxLogSize:   maxLogSize,
		maxLogAge:    maxLogAge,
		compressLogs: compressLogs,
	}
}

// RotateIfNeeded archives filePath to archives/<name>-<timestamp>.tar.gz and empties it
// once it has reached maxLogSize, then deletes expired archives.
func (r *LogRotator) RotateIfNeeded(filePath string) error {
	info, err := os.Stat(filePath)
	if os.IsNotExist(err) {
		return nil // File doesn't exist yet, no rotation needed
	}
	if err != nil {
		return fmt.Errorf("failed to stat log file: %w", err)
	}
	if info.Size() < r.maxLogSize {
		return nil
	}

	base := filepath.Base(filePath)
	archivePath := filepath.Join(r.logDir, "archives", fmt.Sprintf("%s-%s.tar.gz",
		strings.TrimSuffix(base, filepath.Ext(base)), time.Now().Format("2006-01-02-15-04-05")))

	if err := writeArchive(archivePath, filePath, info); err != nil {
		os.Remove(archivePath) // no half-written archives
		return fmt.Errorf("failed to archive %s: %w", base, err)
	}
	if err := os.Truncate(filePath, 0); err != nil {
		return fmt.Errorf("failed to empty %s after archiving: %w", base, err)
	}
	return r.CleanupOldArchives()
}

// writeArchive writes a .tar.gz holding filePath. Every close is checked: a failed final
// flush would otherwise leave a corrupt archive while the log itself gets emptied.
func writeArchive(archivePath, filePath string, info os.FileInfo) error {
	os.MkdirAll(filepath.Dir(archivePath), 0755) // if this fails, Create reports why
	src, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	err = tw.WriteHeader(&tar.Header{
		Name:    info.Name(),
		Size:    info.Size(),
		Mode:    int64(info.Mode().Perm()),
		ModTime: info.ModTime(),
	})
	if err == nil {
		_, err = io.CopyN(tw, src, info.Size())
	}
	return errors.Join(err, tw.Close(), gz.Close(), dst.Close())
}

// CleanupOldArchives deletes files older than maxLogAge days from the log and archive dirs.
func (r *LogRotator) CleanupOldArchives() error {
	err := r.cleanupDirectory(r.logDir)
	archivesDir := filepath.Join(r.logDir, "archives")
	if _, statErr := os.Stat(archivesDir); statErr == nil {
		err = errors.Join(err, r.cleanupDirectory(archivesDir))
	}
	return err
}

func (r *LogRotator) cleanupDirectory(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("failed to read directory %s: %w", dir, err)
	}

	cutoff := time.Now().AddDate(0, 0, -r.maxLogAge)
	for _, entry := range entries {
		info, err := entry.Info()
		if entry.IsDir() || err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("failed to remove old file %s: %w", entry.Name(), err)
		}
	}
	return nil
}
