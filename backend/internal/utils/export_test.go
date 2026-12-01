package utils

import (
	"os"
)

// Test-only hooks for the external utils_test package.
var (
	IPInfoBaseURL   = &ipInfoBaseURL
	IPInfoRateLimit = &ipInfoRateLimit
	StorageInfo     = getStorageInfo
	AppStorageInfo  = getAppStorageInfo
	CleanupUnit     = &cleanupUnit
	InterfaceAddrs  = &interfaceAddrs
	LocalIP         = getLocalIP
)

func (l *Logger) LogErrorForTest(msg string, err error) { l.logError(msg, err) }
func (l *Logger) RunCleanupForTest()                    { l.runCleanup() }

// CloseFileForTest closes a level's file behind the logger's back (simulates a failed handle).
func (l *Logger) CloseFileForTest(level LogLevel) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.files[level].Close()
}

// FileForTest returns the open file of a level (nil if none).
func (l *Logger) FileForTest(level LogLevel) *os.File {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.files[level]
}
