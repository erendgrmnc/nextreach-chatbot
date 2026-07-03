//go:build integration

// Package integration exercises the store, orchestrator and HTTP layers
// against a real Postgres (plan §9). The suite reads TEST_DATABASE_URL;
// scripts/test.sh --integration (or test.bat --integration) provisions an
// ephemeral postgres:16 container and points the tests at it.
package integration

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for goose
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"nextreach/internal/store"
	"nextreach/migrations"
)

const (
	databaseURLEnv = "TEST_DATABASE_URL"

	// The container may still be booting when the suite starts; mirror
	// cmd/server/main.go's connect retry.
	databaseConnectAttempts = 30
	databaseConnectBackoff  = time.Second
)

var (
	testPool  *pgxpool.Pool
	testStore *store.Store
)

func TestMain(m *testing.M) {
	databaseURL := os.Getenv(databaseURLEnv)
	if databaseURL == "" {
		fmt.Printf("skipping integration tests: %s is not set (run scripts/test.sh --integration to provision an ephemeral database)\n", databaseURLEnv)
		os.Exit(0)
	}

	if err := applyMigrations(databaseURL); err != nil {
		fmt.Printf("integration setup: %v\n", err)
		os.Exit(1)
	}

	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		fmt.Printf("integration setup: connecting pool: %v\n", err)
		os.Exit(1)
	}
	testPool = pool
	testStore = store.New(pool)

	exitCode := m.Run()
	pool.Close()
	os.Exit(exitCode)
}

// applyMigrations mirrors cmd/server/main.go: goose over database/sql via the
// pgx stdlib driver, with the embedded migration FS.
func applyMigrations(databaseURL string) error {
	database, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("opening database for migrations: %w", err)
	}
	defer database.Close()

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

// resetMutableTables truncates everything a test mutates. The seeded KB
// tables (kb_documents, answer_templates) survive so retrieval keeps working.
func resetMutableTables(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(),
		`TRUNCATE entities, sessions, conversations, messages, contact_requests, events, idempotency_keys
		 RESTART IDENTITY CASCADE`)
	require.NoError(t, err, "truncating mutable tables")
}
