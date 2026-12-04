package sqlite_test

import (
	"os"
	"path/filepath"
	"testing"

	"webhook-delivery-service/internal/sqlite"
)

func TestPathUsesEnvAndCreatesParent(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "nested", "app.db")
	t.Setenv("APP_DB", want)

	got, err := sqlite.AppPath()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("path = %s, want %s", got, want)
	}
	if _, err := os.Stat(filepath.Dir(want)); err != nil {
		t.Fatal(err)
	}
}

func TestPathUsesFallback(t *testing.T) {
	root := t.TempDir()
	fallback := filepath.Join(root, "data", "delivery", "delivery.db")
	t.Setenv("DELIVERY_DB", "")

	got, err := sqlite.Path("DELIVERY_DB", fallback)
	if err != nil {
		t.Fatal(err)
	}
	if got != fallback {
		t.Fatalf("path = %s, want %s", got, fallback)
	}
	if _, err := os.Stat(filepath.Dir(fallback)); err != nil {
		t.Fatal(err)
	}
}

func TestOpenEnforcesForeignKeys(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	var on int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&on); err != nil {
		t.Fatal(err)
	}
	if on != 1 {
		t.Fatalf("foreign_keys = %d", on)
	}
}
