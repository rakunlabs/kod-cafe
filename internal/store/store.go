// Package store opens the database and keeps its tables up to date.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/rakunlabs/muz"
	_ "modernc.org/sqlite"

	authstore "github.com/rakunlabs/kod-cafe/internal/store/auth"
)

// AuthPrefix is in front of the names of the tables for users and OAuth.
const AuthPrefix = "auth_"

// Config says where the data is.
type Config struct {
	// Postgres is the address of a PostgreSQL database, such as
	// "postgres://user:pass@localhost/kod". It wins over SQLite.
	Postgres string `cfg:"postgres" log:"-"`
	// SQLite is a file, for small servers.
	SQLite string `cfg:"sqlite" default:"kod-cafe.db"`
}

//go:embed migrations
var migrations embed.FS

// Store has everything in one database.
type Store struct {
	*authstore.Store
	db *sql.DB
}

// Open connects and creates the tables that are missing.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	name, source, dialect := "pgx", cfg.Postgres, authstore.Postgres
	if cfg.Postgres == "" {
		name, dialect = "sqlite", authstore.SQLite
		source = "file:" + cfg.SQLite +
			"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	}

	db, err := sql.Open(name, source)
	if err != nil {
		return nil, fmt.Errorf("open database; %w", err)
	}

	st, err := setup(ctx, db, dialect)
	if err != nil {
		_ = db.Close()

		return nil, err
	}

	return st, nil
}

func setup(ctx context.Context, db *sql.DB, dialect authstore.Dialect) (*Store, error) {
	driver := muz.NewSQLiteDriver(db, "migrations", slog.Default())
	if dialect == authstore.Postgres {
		driver = muz.NewPostgresDriver(db, "migrations", slog.Default())
		driver.LockKey = "muz:kod-cafe:migrations"
	}

	m := muz.Migrate{Path: "migrations", FS: migrations, Extension: ".sql"}
	if err := m.Migrate(ctx, driver); err != nil {
		return nil, fmt.Errorf("migrate; %w", err)
	}

	auth, err := authstore.New(db, authstore.Config{Dialect: dialect, TablePrefix: AuthPrefix})
	if err != nil {
		return nil, fmt.Errorf("auth store; %w", err)
	}

	return &Store{Store: auth, db: db}, nil
}

// Close disconnects.
func (s *Store) Close() error { return s.db.Close() }

// Ping says whether the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
