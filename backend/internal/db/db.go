package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 15
	cfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// Migrate applies all pending migrations from dir (e.g. "migrations").
// Nothing lives in the "public" schema: the migration bookkeeping table is core.schema_migrations
// and every module has its own schema (core, crm, catalog, pos, ...), created by the migrations.
func Migrate(dir, databaseURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	// golang-migrate keeps its bookkeeping table before the first migration runs, so its schema must exist.
	_, err = conn.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS core")
	conn.Close(ctx)
	if err != nil {
		return err
	}

	// golang-migrate's pgx/v5 driver expects the "pgx5://" scheme.
	url := "pgx5://" + trimScheme(databaseURL)
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	url += sep + "x-migrations-table=%22core%22.%22schema_migrations%22&x-migrations-table-quoted=1"
	m, err := migrate.New("file://"+dir, url)
	if err != nil {
		return err
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func trimScheme(u string) string {
	for _, p := range []string{"postgresql://", "postgres://"} {
		if len(u) > len(p) && u[:len(p)] == p {
			return u[len(p):]
		}
	}
	return u
}
