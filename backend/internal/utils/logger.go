package utils

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"sharex/internal/config"
)

// Version is the build version, set by main from -ldflags "-X main.version=...".
var Version = "dev"

const banner = `
   _____    ____   __  ___    ____
  / ___/   /  _/  /  |/  /   / __ \
  \__ \    / /   / /|_/ /   / /_/ /
 ___/ /_ _/ /_ _/ /  / /_ _/ ____/
/____/(_)___/(_)_/  /_/(_)_/
`

const (
	// ANSI color codes
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorWhite  = "\033[37m"
)

type LogLevel string

const (
	DEBUG LogLevel = "DEBUG"
	INFO  LogLevel = "INFO"
	WARN  LogLevel = "WARN"
	ERROR LogLevel = "ERROR"
)

type LogEntry struct {
	Timestamp string      `json:"timestamp"`
	Level     LogLevel    `json:"level"`
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
}

type Logger struct {
	// mu guards files: requests and background goroutines log concurrently, and rotation
	// closes and reopens files (unguarded map writes crash the whole process).
	mu         sync.Mutex
	config     *config.Config
	maxLogSize int64
	rotator    *LogRotator
	files      map[LogLevel]*os.File
	stopChan   chan struct{}
}

var levels = []LogLevel{DEBUG, INFO, WARN, ERROR}

// cleanupUnit is the unit of logging.cleanup_schedule (tests shorten it).
var cleanupUnit = time.Minute

func NewLogger(cfg *config.Config) (*Logger, error) {
	// If logging is disabled globally, return a disabled logger
	if !cfg.Logging.Enabled {
		return &Logger{config: cfg}, nil
	}

	// Validate logging configuration
	if cfg.Logging.CleanupSchedule < 1 {
		return nil, fmt.Errorf("cleanup schedule must be at least 1 minute")
	}

	maxLogSize, err := cfg.GetMaxLogSize()
	if err != nil {
		return nil, fmt.Errorf("invalid max_log_size: %w", err)
	}

	if maxLogSize < 1024 {
		return nil, fmt.Errorf("max log size must be at least 1KB")
	}

	if cfg.Logging.MaxLogAge < 1 {
		return nil, fmt.Errorf("max log age must be at least 1 day")
	}

	// Create the log directory (and archives/ when compressing) up front
	logDirs := []string{cfg.Logging.LogDir}
	if cfg.Logging.CompressLogs {
		logDirs = append(logDirs, filepath.Join(cfg.Logging.LogDir, "archives"))
	}
	for _, dir := range logDirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create log directory: %w", err)
		}
	}

	logger := &Logger{
		config:     cfg,
		maxLogSize: maxLogSize,
		rotator:    NewLogRotator(cfg.Logging.LogDir, maxLogSize, cfg.Logging.MaxLogAge, cfg.Logging.CompressLogs),
		files:      make(map[LogLevel]*os.File),
		stopChan:   make(chan struct{}),
	}

	for _, level := range levels {
		if enabled, _, _, _ := logger.levelSettings(level); enabled {
			if err := logger.reopenFile(level); err != nil {
				return nil, fmt.Errorf("failed to open log file for level %s: %w", level, err)
			}
		}
	}

	// Start background cleanup routine (interval read here, not in the goroutine)
	go logger.startCleanupRoutine(time.Duration(cfg.Logging.CleanupSchedule) * cleanupUnit)

	return logger, nil
}

// InitializeLogger creates a new logger and runs the startup sequence
func InitializeLogger(cfg *config.Config) (*Logger, error) {
	logger, err := NewLogger(cfg)
	if err != nil {
		return nil, err
	}

	// Display startup information
	logger.LogStartup()

	// Run initial cleanup and rotation
	logger.Info("Running initial log cleanup", nil)
	logger.runCleanup()
	logger.Info("Initial log cleanup completed", nil)

	return logger, nil
}

// levelSettings reads a level's config at call time, so changes to cfg take effect.
func (l *Logger) levelSettings(level LogLevel) (enabled, console bool, file, color string) {
	lc := l.config.Logging
	switch level {
	case DEBUG:
		return lc.Debug.Enabled, lc.Debug.ConsoleOutput, lc.Debug.File, colorBlue
	case INFO:
		return lc.Info.Enabled, lc.Info.ConsoleOutput, lc.Info.File, colorWhite
	case WARN:
		return lc.Warn.Enabled, lc.Warn.ConsoleOutput, lc.Warn.File, colorYellow
	}
	return lc.Error.Enabled, lc.Error.ConsoleOutput, lc.Error.File, colorRed
}

func (l *Logger) logPath(level LogLevel) string {
	_, _, file, _ := l.levelSettings(level)
	return filepath.Join(l.config.Logging.LogDir, file)
}

func openLogFile(path string) (*os.File, error) {
	os.MkdirAll(filepath.Dir(path), 0755) // if this fails, OpenFile reports why
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
}

func writeLine(f *os.File, line []byte) error {
	_, err := f.Write(append(line, '\n'))
	return err
}

// writeLocked appends line to the level's file. A closed file (after a failed rotation) or
// one never opened (level enabled after startup) is reopened once and written again.
func (l *Logger) writeLocked(level LogLevel, line []byte) error {
	if f, ok := l.files[level]; ok && writeLine(f, line) == nil {
		return nil
	}
	if err := l.reopenFile(level); err != nil {
		return err
	}
	return writeLine(l.files[level], line)
}

func (l *Logger) log(level LogLevel, message string, data interface{}) {
	enabled, console, _, color := l.levelSettings(level)
	if !l.config.Logging.Enabled || !enabled {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// Rotate before writing when the file has reached max_log_size
	path := l.logPath(level)
	if info, err := os.Stat(path); err == nil && info.Size() >= l.maxLogSize {
		if err := l.rotateLocked(level, path); err != nil {
			l.logErrorLocked("Failed to rotate log file", err)
		}
	}

	jsonData, err := json.Marshal(LogEntry{
		Timestamp: time.Now().Format(time.RFC3339),
		Level:     level,
		Message:   message,
		Data:      data,
	})
	if err != nil {
		l.logErrorLocked("Failed to marshal log entry", err)
		return
	}

	if err := l.writeLocked(level, jsonData); err != nil {
		l.logErrorLocked("Failed to write to log file", err)
	}

	// Only output to console in development environment
	if console && l.config.App.Environment == "development" {
		fmt.Fprintf(os.Stdout, "%s%s%s\n", color, string(jsonData), colorReset)
	}
}

func (l *Logger) Debug(message string, data interface{}) {
	l.log(DEBUG, message, data)
}

func (l *Logger) Info(message string, data interface{}) {
	l.log(INFO, message, data)
}

func (l *Logger) Warn(message string, data interface{}) {
	l.log(WARN, message, data)
}

func (l *Logger) Error(message string, data interface{}) {
	l.log(ERROR, message, data)
}

func (l *Logger) LogStartup() {
	fmt.Print(banner)

	// Get system information
	hostname, _ := os.Hostname()
	ip := getLocalIP()
	goVersion := runtime.Version()
	systemStorage := getStorageInfo(l.config.Storage.BasePath)
	appStorage := getAppStorageInfo(l.config.Storage.BasePath)

	// Print startup information to console only
	fmt.Printf("\n%sSystem Information:%s\n", colorBlue, colorReset)
	fmt.Printf("Version: %s\n", Version)
	fmt.Printf("Environment: %s\n", l.config.App.Environment)
	fmt.Printf("Hostname: %s\n", hostname)
	fmt.Printf("IP Address: %s\n", ip)
	fmt.Printf("Go Version: %s\n", goVersion)

	// The stats maps hold an "error" key instead of numbers when the path can't be read;
	// print that rather than panicking on a type assertion.
	fmt.Printf("\n%sSystem Storage:%s\n", colorBlue, colorReset)
	if e, failed := systemStorage["error"]; failed {
		fmt.Printf("Unavailable: %v\n", e)
	} else {
		fmt.Printf("Total Space: %s\n", formatBytes(systemStorage["total_bytes"].(uint64)))
		fmt.Printf("Free Space: %s\n", formatBytes(systemStorage["free_bytes"].(uint64)))
		fmt.Printf("Used Space: %s\n", formatBytes(systemStorage["used_bytes"].(uint64)))
		fmt.Printf("Used Percentage: %.2f%%\n", systemStorage["used_percent"].(float64))
	}

	fmt.Printf("\n%sApplication Storage:%s\n", colorBlue, colorReset)
	fmt.Printf("Storage Path: %s\n", l.config.Storage.BasePath)
	if e, failed := appStorage["error"]; failed {
		fmt.Printf("Unavailable: %v\n", e)
	} else {
		fmt.Printf("Total Files: %d\n", appStorage["total_files"].(int))
		fmt.Printf("Total Size: %s\n", formatBytes(appStorage["total_size"].(uint64)))
		fmt.Printf("Average File Size: %s\n", formatBytes(appStorage["avg_file_size"].(uint64)))
	}

	fmt.Printf("\n%sConfiguration:%s\n", colorBlue, colorReset)
	fmt.Printf("Port: %d\n", l.config.App.Port)

	maxFileSize, _ := l.config.GetMaxFileSize() // validated by config.LoadConfig
	maxLogSize := l.maxLogSize

	// Print configuration
	fmt.Printf("Max File Size: %s\n", formatBytes(uint64(maxFileSize)))
	fmt.Printf("UUID Format: %s\n", l.config.App.UUIDFormat)
	fmt.Printf("Enable IP Tracking: %v\n", l.config.App.EnableIPTracking)
	fmt.Printf("Storage Path: %s\n", l.config.Storage.BasePath)
	fmt.Printf("Allowed Extensions: %v\n", l.config.Storage.AllowedExtensions)

	// Add logging configuration
	fmt.Printf("\n%sLogging Configuration:%s\n", colorBlue, colorReset)
	fmt.Printf("Log Directory: %s\n", l.config.Logging.LogDir)
	fmt.Printf("Max Log Size: %s\n", formatBytes(uint64(maxLogSize)))
	fmt.Printf("Max Log Age: %d days\n", l.config.Logging.MaxLogAge)
	fmt.Printf("Compress Logs: %v\n", l.config.Logging.CompressLogs)
	fmt.Printf("Cleanup Schedule: %d minutes\n", l.config.Logging.CleanupSchedule)
	fmt.Printf("Log Levels:\n")
	// Get console output status for each log level
	getConsoleStatus := func(enabled bool) string {
		if l.config.App.Environment == "production" {
			return "disabled in production"
		}
		return fmt.Sprintf("%v", enabled)
	}

	// Print log level configuration
	logLevels := []struct {
		name    string
		enabled bool
		console bool
	}{
		{"Debug", l.config.Logging.Debug.Enabled, l.config.Logging.Debug.ConsoleOutput},
		{"Info", l.config.Logging.Info.Enabled, l.config.Logging.Info.ConsoleOutput},
		{"Warn", l.config.Logging.Warn.Enabled, l.config.Logging.Warn.ConsoleOutput},
		{"Error", l.config.Logging.Error.Enabled, l.config.Logging.Error.ConsoleOutput},
	}

	for _, level := range logLevels {
		fmt.Printf("  %s: %v (Console: %s)\n", level.name, level.enabled, getConsoleStatus(level.console))
	}

	// Add storage configuration
	fmt.Printf("\n%sStorage Configuration:%s\n", colorBlue, colorReset)
	fmt.Printf("Storage Path: %s\n", l.config.Storage.BasePath)
	fmt.Printf("Storage Limit: %s\n", l.config.GetStorageLimit())
	fmt.Printf("Allowed Extensions: %v\n", l.config.Storage.AllowedExtensions)

	// Add rate limit configuration
	fmt.Printf("\n%sRate Limit Configuration:%s\n", colorBlue, colorReset)
	fmt.Printf("%s\n", formatRateLimitStatus(l.config.RateLimit))

	fmt.Println()

	// Log the startup event and logger initialization
	l.Info("Application started", map[string]interface{}{
		"version":     Version,
		"environment": l.config.App.Environment,
		"port":        l.config.App.Port,
	})

	l.Info("Logger initialized", map[string]interface{}{
		"log_dir":          l.config.Logging.LogDir,
		"max_log_size":     maxLogSize,
		"max_log_age":      l.config.Logging.MaxLogAge,
		"compress_logs":    l.config.Logging.CompressLogs,
		"cleanup_schedule": l.config.Logging.CleanupSchedule,
	})
}

// interfaceAddrs is net.InterfaceAddrs (tests replace it).
var interfaceAddrs = net.InterfaceAddrs

func getLocalIP() string {
	addrs, _ := interfaceAddrs() // on error: no addresses, "unknown"
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
			return ipnet.IP.String()
		}
	}
	return "unknown"
}

func getStorageInfo(path string) map[string]interface{} {
	var total, free uint64
	if err := GetDiskUsage(path, &total, &free); err != nil {
		return map[string]interface{}{
			"error": err.Error(),
		}
	}
	return map[string]interface{}{
		"total_bytes":  total,
		"free_bytes":   free,
		"used_bytes":   total - free,
		"used_percent": float64(total-free) / float64(total) * 100,
	}
}

func getAppStorageInfo(path string) map[string]interface{} {
	var totalSize uint64
	var fileCount int

	err := filepath.Walk(path, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			totalSize += uint64(info.Size())
			fileCount++
		}
		return nil
	})

	if err != nil {
		return map[string]interface{}{
			"error": err.Error(),
		}
	}

	var avgFileSize uint64
	if fileCount > 0 {
		avgFileSize = totalSize / uint64(fileCount)
	}

	return map[string]interface{}{
		"total_files":   fileCount,
		"total_size":    totalSize,
		"avg_file_size": avgFileSize,
	}
}

func formatBytes(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// formatRateLimitStatus returns a formatted string showing rate limiting configuration
func formatRateLimitStatus(rl struct {
	Enabled     bool   `yaml:"enabled"`
	RedisURL    string `yaml:"redis_url"`
	DefaultRate struct {
		Requests int   `yaml:"requests"`
		Period   int64 `yaml:"period"` // in seconds
	} `yaml:"default_rate"`
	Routes map[string]struct {
		Requests int   `yaml:"requests"`
		Period   int64 `yaml:"period"` // in seconds
	} `yaml:"routes"`
}) string {
	if !rl.Enabled {
		return "Disabled"
	}

	status := fmt.Sprintf("Enabled (Redis: %s)\n", rl.RedisURL)
	status += fmt.Sprintf("  Default Rate: %d requests per %d seconds\n", rl.DefaultRate.Requests, rl.DefaultRate.Period)

	if len(rl.Routes) > 0 {
		status += "  Route-specific limits:\n"
		for route, limit := range rl.Routes {
			status += fmt.Sprintf("    %s: %d requests per %d seconds\n", route, limit.Requests, limit.Period)
		}
	}

	return status
}

// runCleanup rotates oversized log files and deletes archives older than max_log_age.
func (l *Logger) runCleanup() {
	// snapshot the levels under the lock: log() may reopen files concurrently
	l.mu.Lock()
	open := make([]LogLevel, 0, len(l.files))
	for level := range l.files {
		open = append(open, level)
	}
	l.mu.Unlock()

	for _, level := range open {
		path := l.logPath(level)
		if info, err := os.Stat(path); err != nil || info.Size() < l.maxLogSize {
			continue
		}
		l.mu.Lock()
		err := l.rotateLocked(level, path)
		l.mu.Unlock()
		if err != nil {
			l.logError("Failed to rotate log file during cleanup", err)
			continue
		}
		l.Info("Log rotation completed", map[string]interface{}{"file": path, "level": level})
	}

	if err := l.rotator.CleanupOldArchives(); err != nil {
		l.logError("Failed to cleanup old archives", err)
	}
}

func (l *Logger) startCleanupRoutine(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			l.runCleanup()
		case <-l.stopChan:
			return
		}
	}
}

func (l *Logger) Close() error {
	if !l.config.Logging.Enabled {
		return nil
	}

	// Stop the cleanup routine
	close(l.stopChan)

	l.mu.Lock()
	defer l.mu.Unlock()
	errs := []error{l.rotator.CleanupOldArchives()}
	for _, file := range l.files {
		errs = append(errs, file.Close())
	}
	return errors.Join(errs...)
}

// reopenFile (re)opens a level's log file. On failure the level has no open file.
func (l *Logger) reopenFile(level LogLevel) error {
	if file, ok := l.files[level]; ok {
		file.Close()
	}
	file, err := openLogFile(l.logPath(level))
	if err != nil {
		delete(l.files, level)
		return err
	}
	l.files[level] = file
	return nil
}

// rotateLocked archives one level's file and opens a fresh one. Caller holds l.mu.
// The file is reopened even if archiving failed, so logging carries on.
func (l *Logger) rotateLocked(level LogLevel, path string) error {
	if file, ok := l.files[level]; ok {
		file.Close()
		delete(l.files, level)
	}
	return errors.Join(l.rotator.RotateIfNeeded(path), l.reopenFile(level))
}

// logError logs a failure inside the logger itself, from code that doesn't hold l.mu.
func (l *Logger) logError(message string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logErrorLocked(message, err)
}

// logErrorLocked writes the logger's own failures to error.log, with stderr as the last resort.
func (l *Logger) logErrorLocked(message string, err error) {
	// only strings inside, so Marshal can't fail
	jsonData, _ := json.Marshal(LogEntry{
		Timestamp: time.Now().Format(time.RFC3339),
		Level:     ERROR,
		Message:   message,
		Data:      map[string]interface{}{"error": err.Error()},
	})
	if l.writeLocked(ERROR, jsonData) != nil {
		fmt.Fprintln(os.Stderr, string(jsonData))
	}

	// In development mode, print colored output to console
	if l.config.App.Environment == "development" {
		fmt.Fprintf(os.Stdout, "%s%s%s\n", colorRed, string(jsonData), colorReset)
	}
}
