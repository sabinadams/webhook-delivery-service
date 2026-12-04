package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"webhook-delivery-service/internal/sqlite"
)

func main() {
	direction := "up"
	if len(os.Args) > 1 {
		direction = os.Args[1]
	}
	if direction != "up" && direction != "down" {
		log.Fatal("usage: go run ./cmd/migrate [up|down] [app|delivery]")
	}
	only := ""
	if len(os.Args) > 2 {
		only = os.Args[2]
	}

	targets := []struct {
		name string
		path func() (string, error)
		dir  string
	}{
		{"app", sqlite.AppPath, filepath.Join("db", "app", "migrations")},
		{"delivery", sqlite.DeliveryPath, filepath.Join("db", "delivery", "migrations")},
	}
	matched := false
	for _, target := range targets {
		if only != "" && target.name != only {
			continue
		}
		matched = true
		dbPath, err := target.path()
		if err != nil {
			log.Fatal(err)
		}
		migrations, err := filepath.Abs(target.dir)
		if err != nil {
			log.Fatal(err)
		}
		version, dirty, err := apply(direction, dbPath, migrations)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("%s database %s at version %d (dirty=%v)", target.name, dbPath, version, dirty)
	}
	if !matched {
		log.Fatalf("unknown database %q", only)
	}
}

func apply(direction, dbPath, migrations string) (uint, bool, error) {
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
