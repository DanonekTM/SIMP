package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"sharex/internal/config"
	"sharex/internal/middleware"
	"sharex/internal/server"
	"sharex/internal/storage"
	"sharex/internal/utils"
)

// version is stamped by the build: go build -ldflags "-X main.version=1.2.3" (see the workflows / Dockerfile)
var version = "dev"

// fatal is log.Fatal; tests replace it to run main() without exiting
var fatal = log.Fatal

func main() {
	fatal(run("config.yaml"))
}

// run starts the server and returns only when it stops (ListenAndServe always returns an error).
func run(configPath string) error {
	utils.Version = version
	srv, cleanup, err := setup(configPath)
	if err != nil {
		return err
	}
	defer cleanup()
	return fmt.Errorf("server error: %w", srv.ListenAndServe())
}

// setup does everything except listening, so it can be tested.
func setup(configPath string) (*http.Server, func(), error) {
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load config: %w", err)
	}

	logger, err := utils.InitializeLogger(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize logger: %w", err)
	}
	fail := func(msg string, err error) (*http.Server, func(), error) {
		logger.Error(msg, map[string]interface{}{"error": err.Error()})
		logger.Close()
		return nil, nil, fmt.Errorf("%s: %w", msg, err)
	}

	utils.SetIPInfoLogger(logger)

	// Refuse to run in production with the example secrets from config.yaml:
	// a known jwt_secret lets anyone forge an admin session.
	if weak := cfg.WeakSecrets(); len(weak) > 0 {
		if cfg.App.Environment == "production" {
			return fail("Refusing to start", fmt.Errorf("change these config values first: %v", weak))
		}
		logger.Warn("Using example/weak secrets, change them before exposing this server", map[string]interface{}{
			"settings": weak,
		})
	}

	db, err := storage.NewDB(cfg.Database.File)
	if err != nil {
		return fail("Failed to initialize database", err)
	}

	// Create the admin user on first start (config.LoadConfig already created the storage dir)
	created, err := db.EnsureUser(cfg.User.Username, cfg.User.Password)
	if err != nil {
		db.Close()
		return fail("Failed to create user", err)
	}
	if created {
		logger.Info("Created new user", map[string]interface{}{"username": cfg.User.Username})
	}
	if _, err := os.Stat(filepath.Join("frontend", "dist", "index.html")); err != nil {
		db.Close()
		return fail("Frontend files not found in frontend/dist. Please build the frontend first", err)
	}

	rateLimiter, err := middleware.NewRateLimiter(cfg, logger)
	if err != nil {
		db.Close()
		return fail("Failed to initialize rate limiter", err)
	}

	addr := fmt.Sprintf(":%d", cfg.App.Port)
	logger.Info("Starting server", map[string]interface{}{
		"address":     addr,
		"environment": cfg.App.Environment,
	})
	cleanup := func() {
		rateLimiter.Close()
		db.Close()
		logger.Close()
	}
	return &http.Server{Addr: addr, Handler: server.New(cfg, db, logger, rateLimiter)}, cleanup, nil
}
