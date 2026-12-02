package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const schemaMigrationAdvisoryLockID = int64(0x4445544143414431) // "DETACAD1"

// RunMigrations applies every *.sql file in dir exactly once under a Postgres
// session advisory lock so concurrent replicas or CLI runs never race.
func (s *PostgresStorage) RunMigrations(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, schemaMigrationAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, schemaMigrationAdvisoryLockID)
	}()

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var appliedCount int
	var hasUsersTable bool
	if err := conn.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM schema_migrations),
		       to_regclass('public.users') IS NOT NULL
	`).Scan(&appliedCount, &hasUsersTable); err != nil {
		return fmt.Errorf("inspect migration state: %w", err)
	}

	// Only apply canonical init.sql when bootstrapping a fresh database without
	// existing core tables/migrations; incremental migrations handle evolution.
	if appliedCount == 0 || !hasUsersTable {
		initPath := filepath.Join(filepath.Dir(dir), "init.sql")
		body, err := os.ReadFile(initPath)
		if err != nil {
			return fmt.Errorf("base schema %s is required: %w", initPath, err)
		}
		if _, err := conn.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("apply base schema %s: %w", initPath, err)
		}
	}

	for _, name := range names {
		var exists bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if exists {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// MigrationsDir resolves the migration directory for local `go run`, tests and
// the container image without requiring every caller to know the CWD.
func MigrationsDir() string {
	if configured := strings.TrimSpace(os.Getenv("MIGRATIONS_DIR")); configured != "" {
		return configured
	}
	for _, candidate := range []string{"db/migrations", "backend/db/migrations", "/app/db/migrations"} {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

// DB exposes the pool for migration and integration tests. It must not be used
// by handlers; repository methods remain the only application data API.
func (s *PostgresStorage) DB() *sql.DB {
	return s.db
}
