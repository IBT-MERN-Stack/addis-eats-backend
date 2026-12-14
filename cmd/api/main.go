package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/auth"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/notify"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/storage"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/user"
)

type config struct {
	addr      string
	env       string
	origins   []string
	uploadDir string
	smtpHost  string
	smtpPort  int
	smtpUser  string
	smtpPass  string
	smtpFrom  string
}

type application struct {
	config   config
	logger   *slog.Logger // Replaced *log.Logger with *slog.Logger [3, 26]
	dishes   menu.DishReader
	orders   order.Store
	users    user.Store
	tokens   *auth.TokenService
	limiter  *rateLimiter
	files    storage.Store
	notifier notify.Notifier
	wg       sync.WaitGroup // Tracks background goroutines during graceful shutdown
}

func main() {
	env := os.Getenv("ENV")
	if env == "" {
		env = "development"
	}

	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	rawOrigins := os.Getenv("CORS_ORIGINS")
	if rawOrigins == "" {
		rawOrigins = "http://localhost:3000"
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = "supersecretjwtsecret"
	}

	// Environment configuration for upload storage directory
	uploadDir := os.Getenv("UPLOAD_DIR")
	if uploadDir == "" {
		uploadDir = "./uploads"
	}

	smtpHost := os.Getenv("SMTP_HOST")
	if smtpHost == "" {
		smtpHost = "localhost"
	}

	smtpPortStr := os.Getenv("SMTP_PORT")
	smtpPort, _ := strconv.Atoi(smtpPortStr)
	if smtpPort == 0 {
		smtpPort = 1025 // Default MailHog SMTP port
	}

	smtpFrom := os.Getenv("SMTP_SENDER")
	if smtpFrom == "" {
		smtpFrom = "no-reply@addiseats.et"
	}

	// Configure slog Handler based on environment [6, 8]
	var handler slog.Handler
	if env == "development" {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(handler)

	// Initialize Notification provider
	var notifier notify.Notifier
	smtpNotifier, err := notify.NewSMTPNotifier(smtpHost, smtpPort, os.Getenv("SMTP_USER"), os.Getenv("SMTP_PASS"), smtpFrom, logger)
	if err != nil {
		logger.Warn("failed to initialize SMTP notifier, falling back to LogNotifier", "err", err)
		notifier = notify.NewLogNotifier(logger)
	} else {
		notifier = smtpNotifier
	}

	app := &application{
		config: config{
			addr:      addr,
			env:       env,
			origins:   strings.Split(rawOrigins, ","),
			uploadDir: uploadDir,
			smtpHost:  smtpHost,
			smtpPort:  smtpPort,
			smtpFrom:  smtpFrom,
		},
		logger:   logger,
		dishes:   menu.NewMemoryStore(),
		orders:   order.NewMemoryStore(),
		users:    user.NewMemoryStore(),
		tokens:   auth.NewTokenService(jwtSecret),
		limiter:  newRateLimiter(),
		files:    storage.NewLocalStore(uploadDir), // Instantiate local storage provider
		notifier: notifier,
	}

	srv := &http.Server{
		Addr:         addr,
		Handler:      app.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	// Listen for termination signals for graceful shutdown
	shutdownError := make(chan error, 1)

	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
		s := <-quit

		logger.Info("shutting down server", "signal", s.String())

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			shutdownError <- err
			return
		}

		// Wait for in-flight background goroutines to finish
		logger.Info("completing background tasks...")
		app.wg.Wait()
		shutdownError <- nil
	}()

	// Startup log with structured attributes [28]
	logger.Info(
		"starting server",
		"addr", addr,
		"env", env,
		"version", "1.0.0",
		"upload_dir", uploadDir,
	)

	if err := srv.ListenAndServe(); err != nil {
		logger.Error("server startup failed", "err", err)
		os.Exit(1)
	}

	err = <-shutdownError
	if err != nil {
		logger.Error("server shutdown failed", "err", err)
		os.Exit(1)
	}

	logger.Info("server stopped gracefully")
}
