package migrate

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"webhook-delivery-service/internal/sqlite"
)

// Dir finds db/app/migrations by walking up from the working directory.
func Dir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "db", "app", "migrations")
		info, err := os.Stat(candidate)
		if err == nil && info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("db/app/migrations not found")
		}
		dir = parent
	}
}

// Apply runs one migration direction against dbPath and returns the resulting version.
// up applies every pending migration. down reverts the latest one.
func Apply(direction, dbPath string) (uint, bool, error) {
	migrations, err := Dir()
	if err != nil {
		return 0, false, err
	}
	m, err := migrate.New("file://"+migrations, "sqlite://"+dbPath)
	if err != nil {
		return 0, false, err
	}
	defer m.Close()

	switch direction {
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	default:
		return 0, false, fmt.Errorf("unknown direction %q", direction)
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return 0, false, err
	}

	version, dirty, err := m.Version()
	if err != nil {
		return 0, false, err
	}
	return version, dirty, nil
}

// Open migrates dbPath to the latest version and opens it.
func Open(dbPath string) (*sql.DB, error) {
	if _, _, err := Apply("up", dbPath); err != nil {
		return nil, err
	}
	return sqlite.Open(dbPath)
}
