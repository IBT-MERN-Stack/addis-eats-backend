package main

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/auth"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/storage"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/user"
)

type config struct {
	addr    string
	env     string
	origins []string
}

type application struct {
	config config
	logger *slog.Logger // Replaced *log.Logger with *slog.Logger [3, 26]
	dishes menu.DishReader
	orders order.Store
	users  user.Store
	tokens *auth.TokenService
	limiter *rateLimiter
	files storage.Store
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

	// Configure slog Handler based on environment [6, 8]
	var handler slog.Handler
	if env == "development" {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(handler)

	app := &application{
		config: config{
			addr:    addr,
			env:     env,
			origins: strings.Split(rawOrigins, ","),
		},
		logger: logger,
		dishes: menu.NewMemoryStore(),
		orders: order.NewMemoryStore(),
		users:  user.NewMemoryStore(),
		tokens: auth.NewTokenService(jwtSecret),
		limiter: newRateLimiter(),
				files:   storage.NewLocalStore(uploadDir), // Instantiate local storage provider

	}

	srv := &http.Server{
		Addr:         addr,
		Handler:      app.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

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
}
