package config

import (
	"fmt"
	"os"
	"strings"

	"sharex/internal/clientip"
	"sharex/internal/filetypes"
	"sharex/internal/size"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	App struct {
		Environment      string `yaml:"environment"`
		Port             int    `yaml:"port"`
		Domain           string `yaml:"domain"`
		JWTSecret        string `yaml:"jwt_secret"`
		MaxFileSize      string `yaml:"max_file_size"`
		UUIDFormat       string `yaml:"uuid_format"`
		UploadKey        string `yaml:"upload_key"`
		IPInfoToken      string `yaml:"ipinfo_token"`
		EnableIPTracking bool   `yaml:"enable_ip_tracking"`
		// Days after which viewer IPs are blanked from the stats (counts and countries are kept).
		// 0 keeps them forever.
		IPRetentionDays int `yaml:"ip_retention_days"`
	} `yaml:"app"`

	// Proxy says which reverse proxies may tell us the real client IP. See internal/clientip
	// for nginx / ngrok / Cloudflare Tunnel examples. Defaults to Cloudflare when omitted.
	Proxy struct {
		TrustedProxies []string `yaml:"trusted_proxies"`
		ClientIPHeader string   `yaml:"client_ip_header"`
	} `yaml:"proxy"`

	User struct {
		Username string `yaml:"username"`
		Password string `yaml:"password"`
	} `yaml:"user"`

	Database struct {
		File string `yaml:"file"` // Database file path
	} `yaml:"database"`

	Storage struct {
		BasePath          string   `yaml:"base_path"`
		AllowedExtensions []string `yaml:"allowed_extensions"`
		MaxStorage        string   `yaml:"max_storage"`
	} `yaml:"storage"`

	Logging struct {
		Enabled bool   `yaml:"enabled"`
		LogDir  string `yaml:"log_dir"`
		Debug   struct {
			Enabled       bool   `yaml:"enabled"`
			ConsoleOutput bool   `yaml:"console_output"`
			File          string `yaml:"file"`
		} `yaml:"debug"`
		Info struct {
			Enabled       bool   `yaml:"enabled"`
			ConsoleOutput bool   `yaml:"console_output"`
			File          string `yaml:"file"`
		} `yaml:"info"`
		Warn struct {
			Enabled       bool   `yaml:"enabled"`
			ConsoleOutput bool   `yaml:"console_output"`
			File          string `yaml:"file"`
		} `yaml:"warn"`
		Error struct {
			Enabled       bool   `yaml:"enabled"`
			ConsoleOutput bool   `yaml:"console_output"`
			File          string `yaml:"file"`
		} `yaml:"error"`
		MaxLogSize      string `yaml:"max_log_size"`
		MaxLogAge       int    `yaml:"max_log_age"`
		CompressLogs    bool   `yaml:"compress_logs"`
		CleanupSchedule int    `yaml:"cleanup_schedule"`
	} `yaml:"logging"`

	CORS struct {
		Enabled        bool     `yaml:"enabled"`
		AllowedOrigins []string `yaml:"allowed_origins"`
		AllowedMethods []string `yaml:"allowed_methods"`
		AllowedHeaders []string `yaml:"allowed_headers"`
	} `yaml:"cors"`

	RateLimit struct {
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
	} `yaml:"rate_limit"`

	clientIP *clientip.Resolver
}

// ClientIP returns the resolver for real client IPs (built and validated by LoadConfig).
func (c *Config) ClientIP() *clientip.Resolver {
	if c.clientIP == nil {
		c.clientIP, _ = clientip.New(nil, "") // config not from LoadConfig: trust no proxy
	}
	return c.clientIP
}

// SetProxy rebuilds the client IP resolver, e.g. after changing Proxy in tests.
func (c *Config) SetProxy(trusted []string, header string) error {
	r, err := clientip.New(trusted, header)
	if err != nil {
		return err
	}
	c.Proxy.TrustedProxies, c.Proxy.ClientIPHeader, c.clientIP = trusted, header, r
	return nil
}

// GetMaxFileSize returns the max file size in bytes
func (c *Config) GetMaxFileSize() (int64, error) {
	return size.Parse(c.App.MaxFileSize)
}

// GetMaxLogSize returns the max log size in bytes
func (c *Config) GetMaxLogSize() (int64, error) {
	return size.Parse(c.Logging.MaxLogSize)
}

// GetMaxStorage returns the max storage size in bytes
func (c *Config) GetMaxStorage() (int64, error) {
	if c.Storage.MaxStorage == "FULL" {
		return -1, nil // -1 indicates unlimited storage
	}
	return size.Parse(c.Storage.MaxStorage)
}

// IsFullStorageAllowed returns true if storage is set to "FULL"
func (c *Config) IsFullStorageAllowed() bool {
	return c.Storage.MaxStorage == "FULL"
}

// GetStorageLimit returns the storage limit in a human-readable format
func (c *Config) GetStorageLimit() string {
	if c.IsFullStorageAllowed() {
		return "FULL"
	}
	return c.Storage.MaxStorage
}

// ExtensionAllowed reports whether uploads with this extension are accepted (case-insensitive).
func (c *Config) ExtensionAllowed(ext string) bool {
	for _, allowed := range c.Storage.AllowedExtensions {
		if strings.EqualFold(ext, allowed) {
			return true
		}
	}
	return false
}

func LoadConfig(path string) (*Config, error) {
	file, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var config Config
	if err := yaml.Unmarshal(file, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	// Validate size values
	if _, err := config.GetMaxFileSize(); err != nil {
		return nil, fmt.Errorf("invalid max_file_size: %w", err)
	}
	if _, err := config.GetMaxLogSize(); err != nil {
		return nil, fmt.Errorf("invalid max_log_size: %w", err)
	}
	if _, err := config.GetMaxStorage(); err != nil {
		return nil, fmt.Errorf("invalid max_storage: %w", err)
	}

	// Normalise ".JPG" -> "jpg"; no list at all means the built-in defaults (see internal/filetypes)
	if len(config.Storage.AllowedExtensions) == 0 {
		config.Storage.AllowedExtensions = append([]string(nil), filetypes.Default...)
	}
	for i, ext := range config.Storage.AllowedExtensions {
		config.Storage.AllowedExtensions[i] = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	}

	// No proxy section at all: this deployment sits behind Cloudflare, so trust its edge
	// ranges by default. Anyone else reaching the app directly is simply not trusted.
	if config.Proxy.TrustedProxies == nil && config.Proxy.ClientIPHeader == "" {
		config.Proxy.TrustedProxies = []string{"cloudflare"}
		config.Proxy.ClientIPHeader = "CF-Connecting-IP"
	}
	if err := config.SetProxy(config.Proxy.TrustedProxies, config.Proxy.ClientIPHeader); err != nil {
		return nil, fmt.Errorf("invalid proxy config: %w", err)
	}

	// Create necessary directories
	if err := os.MkdirAll(config.Storage.BasePath, 0755); err != nil {
		return nil, err
	}

	if config.Logging.Enabled {
		if err := os.MkdirAll(config.Logging.LogDir, 0755); err != nil {
			return nil, err
		}
	}

	return &config, nil
}

// WeakSecrets lists settings still holding the example values or too short to be safe.
func (c *Config) WeakSecrets() []string {
	var weak []string
	if c.App.JWTSecret == "" || c.App.JWTSecret == "your-secret-key-here" || len(c.App.JWTSecret) < 32 {
		weak = append(weak, "app.jwt_secret (use 32+ random characters)")
	}
	if c.App.UploadKey == "" || c.App.UploadKey == "your-upload-key" {
		weak = append(weak, "app.upload_key")
	}
	if c.User.Password == "" || c.User.Password == "password" {
		weak = append(weak, "user.password")
	}
	return weak
}
