// Command server is the single NextReach deployable: it applies migrations,
// wires the LLM provider (OpenAI-compatible or keyless mock), and serves the
// API plus the embedded frontend from one origin (plan §2-§3).
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
	_ "time/tzdata" // distroless images ship no tz database

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for goose
	"github.com/pressly/goose/v3"

	"nextreach/internal/httpapi"
	"nextreach/internal/llm"
	"nextreach/internal/orchestrator"
	"nextreach/internal/store"
	"nextreach/internal/web"
	"nextreach/migrations"
)

const (
	defaultPort       = "8080"
	defaultLLMBaseURL = "https://api.openai.com/v1"
	defaultLLMModel   = "gpt-4o-mini"
	defaultAdminZone  = "Europe/Istanbul"

	// insecureDevAdminToken is the well-known local-dev token the deploy
	// scripts default to; the server warns loudly when it sees it.
	insecureDevAdminToken = "dev-admin-token"

	databaseConnectAttempts = 15
	databaseConnectBackoff  = 2 * time.Second

	// Slowloris protection; WriteTimeout stays unset because SSE turns
	// legitimately run for minutes across LLM retries.
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	// Prefer the direct connection when the platform provides both (Neon
	// injects DATABASE_URL_UNPOOLED): pgx and goose use prepared statements,
	// whose names collide across a transaction-mode pgbouncer pool and crash
	// boot migrations with "prepared statement name is already in use".
	databaseURL := os.Getenv("DATABASE_URL_UNPOOLED")
	if databaseURL == "" {
		databaseURL = os.Getenv("DATABASE_URL")
	}
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	if err := applyMigrations(databaseURL); err != nil {
		return err
	}

	pool, err := connectWithRetry(databaseURL, logger)
	if err != nil {
		return err
	}
	defer pool.Close()

	storage := store.New(pool)
	provider := buildProvider(logger)
	agentOrchestrator := orchestrator.New(provider, storage, logger)

	adminZone, err := time.LoadLocation(envOrDefault("ADMIN_TZ", defaultAdminZone))
	if err != nil {
		return fmt.Errorf("loading ADMIN_TZ: %w", err)
	}

	// The admin view exposes every lead's PII - never fall back to a
	// publicly-known token.
	adminToken := os.Getenv("ADMIN_TOKEN")
	if adminToken == "" {
		return fmt.Errorf("ADMIN_TOKEN is required (the admin view exposes lead PII)")
	}
	if adminToken == insecureDevAdminToken {
		logger.Warn("ADMIN_TOKEN is the well-known dev default - use a real secret anywhere reachable from the internet")
	}

	server := httpapi.New(httpapi.Config{
		Store:        storage,
		Orchestrator: agentOrchestrator,
		AdminToken:   adminToken,
		AdminZone:    adminZone,
		Logger:       logger,
		Static:       web.Handler(),
		TrustProxy:   envIsTrue("TRUST_PROXY"),
	})

	address := ":" + envOrDefault("PORT", defaultPort)
	logger.Info("listening", "address", address, "llm", provider.Name())
	httpServer := &http.Server{
		Addr:              address,
		Handler:           server.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
	return httpServer.ListenAndServe()
}

// buildProvider picks the adapter: unset LLM_API_KEY means the keyless mock
// (plan §2 decisions).
func buildProvider(logger *slog.Logger) llm.Provider {
	apiKey := os.Getenv("LLM_API_KEY")
	if apiKey == "" {
		logger.Info("LLM_API_KEY unset - using keyless mock adapter")
		return llm.NewMock()
	}
	baseURL := envOrDefault("LLM_BASE_URL", defaultLLMBaseURL)
	model := envOrDefault("LLM_MODEL", defaultLLMModel)
	return llm.NewOpenAI(baseURL, model, apiKey).
		WithReasoningFormat(os.Getenv("LLM_REASONING_FORMAT"))
}

func connectWithRetry(databaseURL string, logger *slog.Logger) (*pgxpool.Pool, error) {
	ctx := context.Background()
	var lastErr error
	for attempt := 1; attempt <= databaseConnectAttempts; attempt++ {
		pool, err := pgxpool.New(ctx, databaseURL)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}
		lastErr = err
		logger.Info("waiting for database", "attempt", attempt, "error", err)
		time.Sleep(databaseConnectBackoff)
	}
	return nil, fmt.Errorf("database unreachable after %d attempts: %w", databaseConnectAttempts, lastErr)
}

func applyMigrations(databaseURL string) error {
	database, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("opening database for migrations: %w", err)
	}
	defer database.Close()

	// The connect retry lives here too: migrations are the first DB touch.
	var pingErr error
	for attempt := 1; attempt <= databaseConnectAttempts; attempt++ {
		if pingErr = database.Ping(); pingErr == nil {
			break
		}
		time.Sleep(databaseConnectBackoff)
	}
	if pingErr != nil {
		return fmt.Errorf("database unreachable for migrations: %w", pingErr)
	}

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("setting goose dialect: %w", err)
	}
	if err := goose.Up(database, "."); err != nil {
		return fmt.Errorf("applying migrations: %w", err)
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envIsTrue(key string) bool {
	value := os.Getenv(key)
	return value == "1" || value == "true"
}
