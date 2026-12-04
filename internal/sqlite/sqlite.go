package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Open opens a SQLite database and enforces foreign keys.
func Open(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := "file://" + abs + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// AppPath resolves APP_DB, defaulting to data/app/app.db.
func AppPath() (string, error) {
	return Path("APP_DB", filepath.Join("data", "app", "app.db"))
}

// OpenApp resolves the app database path and opens it.
func OpenApp() (*sql.DB, string, error) {
	path, err := AppPath()
	if err != nil {
		return nil, "", err
	}
	db, err := Open(path)
	if err != nil {
		return nil, "", err
	}
	return db, path, nil
}

// Placeholders returns n comma-separated SQL placeholders.
func Placeholders(n int) string {
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

// Path resolves envKey to an absolute database path and creates its parent directory.
// An empty variable uses fallback.
func Path(envKey, fallback string) (string, error) {
	path := os.Getenv(envKey)
	if path == "" {
		path = fallback
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	return abs, nil
}
