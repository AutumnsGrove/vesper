// Package store is the only place that talks to SQLite: it opens the database, applies the migrations and
// takes the snapshot the update watcher asks for. It writes no sockets, holds no server and knows nothing
// about HTTP, so a test opens a temporary database and reads real rows.
//
// The file is SQLite with WAL and a single connection. One writer is the rule (AGENTS.md, "Traps already
// paid for"): a second concurrent writer under WAL is how "database is locked" becomes a support ticket.
// Capping the pool at one connection serialises every statement through it, which is slower than a read
// pool and much easier to be correct about; the read pool arrives with the first endpoint that needs it.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // cgo-free SQLite: CGO_ENABLED=0 is an invariant (AGENTS.md)
)

// Name is the database file inside the data directory. The update watcher names the same file when it
// decides whether there is anything to snapshot, so this and deploy/watcher/update.sh move together.
const Name = "vesper.db"

// SnapshotName is the pre-update snapshot inside the data directory. deploy/watcher/update.sh names the same
// path when it decides whether a snapshot this run wrote is there to restore.
const SnapshotName = "backups/pre-update.db"

// DirMode and FileMode keep the library private: text is the irreplaceable part, and the box is shared with
// other services whose users have no business reading it.
const (
	DirMode  fs.FileMode = 0o700
	FileMode fs.FileMode = 0o600
)

// migrations is the append-only sequence, ordered by file name. The number in the name is the position;
// PRAGMA user_version is how many have been applied.
//
//go:embed migrations/*.sql
var migrations embed.FS

// Store is an open database. Close it when the process ends; nothing here holds a background goroutine.
type Store struct {
	db   *sql.DB
	path string
}

// Open creates or opens the database in dir, applies any migrations this build has not run yet, and returns
// it ready to use. dir is created if it does not exist.
func Open(ctx context.Context, dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("no data directory: set VESPER_DATA_DIR")
	}
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return nil, fmt.Errorf("create data directory %s: %w", dir, err)
	}
	path := filepath.Join(dir, Name)

	// The pragmas are per connection and modernc applies them on open. journal_mode is persistent, but
	// stating it here means a database file that arrived without WAL (restored, copied) is fixed on open.
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: one writer, and no second connection to surprise it (AGENTS.md).
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	s := &Store{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	// sqlite creates the file with the process umask, which on the box is whatever the shell had. The
	// library is private, so the mode is set rather than inherited.
	if err := os.Chmod(path, FileMode); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set mode on %s: %w", path, err)
	}
	return s, nil
}

// Path is the database file. doctor reports it; nothing else should need it.
func (s *Store) Path() string { return s.path }

// OpenReadOnly opens an existing database without creating, migrating or changing permissions, so doctor can
// look at an installation without being a thing that changes it. A missing file is an error: there is
// nothing to read.
func OpenReadOnly(ctx context.Context, dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("no data directory: set VESPER_DATA_DIR")
	}
	path := filepath.Join(dir, Name)
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	return &Store{db: db, path: path}, nil
}

// Close releases the connection. It is safe to call once.
func (s *Store) Close() error { return s.db.Close() }

// migrate applies every migration after the recorded version, each in its own transaction together with the
// version bump, so a failed migration leaves the previous version intact rather than half a schema.
func (s *Store) migrate(ctx context.Context) error {
	names, err := migrationNames()
	if err != nil {
		return err
	}

	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > len(names) {
		return fmt.Errorf("database schema is version %d but this build knows %d: it was written by a newer "+
			"Vesper, and running it would be a downgrade", version, len(names))
	}
	if version == len(names) {
		return nil
	}

	for i := version; i < len(names); i++ {
		body, err := migrations.ReadFile("migrations/" + names[i])
		if err != nil {
			return fmt.Errorf("read migration %s: %w", names[i], err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", names[i], err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", names[i], err)
		}
		// PRAGMA cannot take a bound parameter, and the value is this loop's index.
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(i+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", names[i], err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", names[i], err)
		}
	}
	return nil
}

func migrationNames() ([]string, error) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names, nil
}

// SchemaVersion is how many migrations have been applied, and how many this build knows about.
func (s *Store) SchemaVersion(ctx context.Context) (applied, known int, err error) {
	names, err := migrationNames()
	if err != nil {
		return 0, 0, err
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&applied); err != nil {
		return 0, 0, fmt.Errorf("read schema version: %w", err)
	}
	return applied, len(names), nil
}

// JournalMode reports the journal mode SQLite actually chose, which is not always the one asked for: a
// filesystem that cannot do WAL silently falls back, and that fallback is a performance and concurrency
// property worth seeing. doctor asks rather than assuming.
func (s *Store) JournalMode(ctx context.Context) (string, error) {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return "", fmt.Errorf("read journal mode: %w", err)
	}
	return mode, nil
}

// QuickCheck is SQLite's own structural check. It is cheap and it is the one thing that knows whether the
// file is a database at all, so doctor runs it rather than trusting that opening succeeded.
func (s *Store) QuickCheck(ctx context.Context) error {
	var result string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("quick_check reported %q", result)
	}
	return nil
}

// Snapshot copies the database to path, consistently, while the database stays open and serving.
//
// It writes a temporary file and renames it into place, because VACUUM INTO refuses an existing target and
// a rename is atomic: the update watcher's rule is that a snapshot file exists only when this run wrote it,
// so a half-written one would be worse than none. The returned size is what was written, which the caller
// prints: a backup whose size nobody looked at is a backup nobody checked.
func (s *Store) Snapshot(ctx context.Context, path string) (int64, error) {
	if path == "" {
		return 0, errors.New("no snapshot path")
	}
	if err := os.MkdirAll(filepath.Dir(path), DirMode); err != nil {
		return 0, fmt.Errorf("create snapshot directory: %w", err)
	}
	tmp := path + ".tmp"
	// A leftover temporary file from a killed run would also be refused by VACUUM INTO.
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("remove stale %s: %w", tmp, err)
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return 0, fmt.Errorf("snapshot to %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, FileMode); err != nil {
		return 0, fmt.Errorf("set mode on %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return 0, fmt.Errorf("move snapshot into %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("stat snapshot %s: %w", path, err)
	}
	return info.Size(), nil
}
