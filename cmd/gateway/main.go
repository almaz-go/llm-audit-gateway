package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"llm-audit-gateway/internal/proxy"
	"llm-audit-gateway/internal/storage"
)

func main() {
	// Initialize structured JSON logging for production observability
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// Fetch database credentials from environment variables (fallback to local Docker setup)
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://audit_user:secret@localhost:5432/audit_logs?sslmode=disable"
	}

	ctx := context.Background()

	// Initialize PostgreSQL connection pool
	store, err := storage.NewPostgresStorage(ctx, dbURL)
	if err != nil {
		logger.Error("failed to connect to db", "error", err)
		os.Exit(1)
	}

	// Initialize the main LLM Gateway
	gateway, err := proxy.NewGateway("https://api.openai.com", store, logger)
	if err != nil {
		logger.Error("failed to initialize gateway", "error", err)
		os.Exit(1)
	}

	// Setup routing and middleware
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", proxy.AuthAndRateLimit(gateway.HandleChat))
	mux.HandleFunc("/events/export", gateway.HandleExport)

	srv := &http.Server{
		Addr:    ":8080",
		Handler: mux,
	}

	// Start the server in a separate goroutine to allow graceful shutdown listening
	go func() {
		logger.Info("starting server", "port", 8080)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	// Graceful Shutdown mechanism: intercept OS signals (Ctrl+C / SIGTERM)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("shutting down server...")

	// Allow 5 seconds for existing connections/streams to finish before killing the process
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("server forced to shutdown", "error", err)
	}
	logger.Info("server exited properly")
}