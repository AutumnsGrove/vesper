package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/store"
)

func open(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	s, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("Open(%q): %v", dir, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

// TestOpenAppliesEveryMigration is the one test that would fail if the migrations were never run: it asserts
// the tables PLAN.md §Data names exist and that the recorded version matches the embedded count.
func TestOpenAppliesEveryMigration(t *testing.T) {
	ctx := context.Background()
	s, dir := open(t)

	applied, known, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if applied != known || known == 0 {
		t.Fatalf("schema version %d of %d, want both equal and non-zero", applied, known)
	}

	db, err := sql.Open("sqlite", "file:"+s.Path()+"?mode=ro")
	if err != nil {
		t.Fatalf("open read-only: %v", err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		if strings.HasPrefix(name, "sqlite_") {
			continue
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}

	want := []string{"assemblies", "bookmarks", "chapters", "chunks", "doc_appearance", "docs", "jobs", "positions", "segments", "settings"}
	if !slices.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}

	// The database file lives in the directory it was given, with the name the update watcher looks for.
	if s.Path() != filepath.Join(dir, store.Name) {
		t.Errorf("Path() = %q, want %q", s.Path(), filepath.Join(dir, store.Name))
	}
}

// TestOpenIsIdempotent covers the box: the container restarts on every update, and a restart must not try to
// re-apply a schema that is already there.
func TestOpenIsIdempotent(t *testing.T) {
	ctx := context.Background()
	first, dir := open(t)
	_, known, err := first.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if closeErr := first.Close(); closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	second, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = second.Close() }()

	applied, knownAgain, err := second.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion after reopen: %v", err)
	}
	if applied != known || knownAgain != known {
		t.Errorf("after reopen version %d of %d, want %d of %d", applied, knownAgain, known, known)
	}
}

// TestOpenRefusesANewerSchema is the downgrade guard: the update watcher can put an older image back beside a
// database a newer one already migrated, and the older build must refuse rather than write through it.
func TestOpenRefusesANewerSchema(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, store.Name)

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("prepare database: %v", err)
	}
	if _, execErr := db.ExecContext(ctx, "PRAGMA user_version = 999"); execErr != nil {
		t.Fatalf("set user_version: %v", execErr)
	}
	if closeErr := db.Close(); closeErr != nil {
		t.Fatalf("close: %v", closeErr)
	}

	_, err = store.Open(ctx, dir)
	if err == nil {
		t.Fatal("Open accepted a database from a newer build")
	}
	if !strings.Contains(err.Error(), "newer") {
		t.Errorf("error %q does not say the database is newer", err)
	}
}

func TestOpenSetsPrivateModes(t *testing.T) {
	_, dir := open(t)
	info, err := os.Stat(filepath.Join(dir, store.Name))
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if got := info.Mode().Perm(); got != store.FileMode {
		t.Errorf("database mode = %o, want %o", got, store.FileMode)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat data directory: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != store.DirMode {
		t.Errorf("data directory mode = %o, want %o", got, store.DirMode)
	}
}

// TestOpenRequiresADirectory covers the mistake a missing VESPER_DATA_DIR makes: opening SQLite in memory and
// losing the library on restart, silently.
func TestOpenRequiresADirectory(t *testing.T) {
	if _, err := store.Open(context.Background(), ""); err == nil {
		t.Fatal("Open accepted an empty data directory")
	}
}

func TestJournalIsWAL(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)

	var mode string
	db, err := sql.Open("sqlite", "file:"+s.Path()+"?mode=ro")
	if err != nil {
		t.Fatalf("open read-only: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if strings.ToLower(mode) != "wal" {
		t.Errorf("journal mode = %q, want wal", mode)
	}
}
