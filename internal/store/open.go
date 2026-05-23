package store

import (
	"database/sql"
	"fmt"
	"strings"

	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

func Open(dsn string) (*Store, error) {
	if dsn == "" {
		dsn = "stitch.db"
	}

	driver, connStr := parseDSN(dsn)

	switch driver {
	case DriverSQLite:
		return openSQLite(connStr)
	case DriverPostgres:
		return openPostgres(connStr)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", driver)
	}
}

func parseDSN(dsn string) (Driver, string) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return DriverPostgres, dsn
	}
	if strings.HasPrefix(dsn, "sqlite://") {
		return DriverSQLite, strings.TrimPrefix(dsn, "sqlite://")
	}
	return DriverSQLite, dsn
}

func openSQLite(path string) (*Store, error) {
	connStr := path + "?_journal_mode=WAL&_foreign_keys=on&_busy_timeout=5000"
	db, err := sql.Open("sqlite", connStr)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	db.SetMaxOpenConns(1)

	s := &Store{db: db, driver: DriverSQLite}
	if err := s.Migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func openPostgres(connStr string) (*Store, error) {
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)

	s := &Store{db: db, driver: DriverPostgres}
	if err := s.Migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
