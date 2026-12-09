// Package doctor answers one question: is this installation able to work? It reports, it does not repair.
//
// Everything it checks is local. It deliberately makes no network calls, so it is fast on a phone tether, it
// is safe to run while a chapter is being narrated, and it cannot spend money. The one check that needs the
// network, whether the voice box answers, belongs to the voice chain (S4) and is not a reason for doctor to
// open a socket.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AutumnsGrove/vesper/internal/human"
	"github.com/AutumnsGrove/vesper/internal/store"
)

// Status is the outcome of one check. Fail is the only one that changes the exit code; a warning is something
// the operator should read but not something that stops the service.
type Status string

const (
	// OK means the thing was found and looked right.
	OK Status = "ok"
	// Warn means it works but is worth knowing: low disk, a secret set to an empty value, no database yet.
	Warn Status = "warn"
	// Fail means the installation cannot do its job.
	Fail Status = "fail"
)

// Check is one named result. Detail never contains a secret value: presence only (docs/STANDARDS.md §6).
type Check struct {
	Name   string
	Status Status
	Detail string
}

// Options is what the caller knows and the checks cannot.
type Options struct {
	// Version is the build stamp, reported by the build check.
	Version string

	// DataDir is where the database lives. Empty means the check fails: the process was started without
	// the one variable that says where the library is.
	DataDir string

	// Env is the process environment as a name to value map. main builds it from os.Environ; a test
	// supplies one directly, which is also how the "VESPER_TOKEN_*" names are found without guessing.
	Env map[string]string

	// MinFreeBytes is the disk floor. Below this the reading pane runs out of room mid-chapter.
	MinFreeBytes int64
}

// defaultMinFree is the floor for the working set. PLAN.md sizes it at 8 GiB of audio and the box has
// measured 189 GB free, so this is a warning line rather than a planned limit.
const defaultMinFree = 2 << 30 // 2 GiB

// voiceBoxVar is the address list of the voice boxes (docs/INSTALL.md), the first config the binary reads.
const voiceBoxVar = "VESPER_TTS_URL"

// secretVars are the names doctor reports presence for, in the order they appear. A value is never printed.
var secretVars = []string{
	"VESPER_TTS_URL",
	"VESPER_TTS_KEY",
	"VESPER_OPENROUTER_KEY",
}

// Run performs every check and returns them in report order. It returns an error only for a failure that
// stopped a check from running at all; a check that fails is a Check with Status Fail.
func Run(ctx context.Context, opts Options) ([]Check, error) {
	minFree := opts.MinFreeBytes
	if minFree == 0 {
		minFree = defaultMinFree
	}

	checks := []Check{{Name: "build", Status: OK, Detail: opts.Version}}

	dataCheck, dirOK := checkDataDir(opts.DataDir)
	checks = append(checks, dataCheck)

	dbCheck, store := checkDatabase(ctx, opts.DataDir, dirOK)
	checks = append(checks, dbCheck)
	if store != nil {
		defer func() { _ = store.Close() }()
	}

	checks = append(checks, checkDisk(opts.DataDir, dirOK, minFree))
	checks = append(checks, checkConfig(opts.Env))
	return checks, nil
}

// Failed reports whether any check failed, which is what the command's exit code follows.
func Failed(checks []Check) bool {
	for _, c := range checks {
		if c.Status == Fail {
			return true
		}
	}
	return false
}

func checkDataDir(dir string) (Check, bool) {
	if dir == "" {
		return Check{
			Name:   "data",
			Status: Fail,
			Detail: "no VESPER_DATA_DIR; the library has nowhere to live",
		}, false
	}
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return Check{
			Name:   "data",
			Status: Fail,
			Detail: fmt.Sprintf("%s does not exist; run deploy/install.sh or start the server once, which creates it", dir),
		}, false
	}
	if err != nil {
		return Check{Name: "data", Status: Fail, Detail: fmt.Sprintf("%s: %v", dir, err)}, false
	}
	if !info.IsDir() {
		return Check{Name: "data", Status: Fail, Detail: fmt.Sprintf("%s is not a directory", dir)}, false
	}

	// Writing a file and removing it is the only honest test of writability: a mode bit lies when the
	// directory is owned by someone else, and a full disk also fails here.
	probe := filepath.Join(dir, ".doctor-write-test")
	if err := os.WriteFile(probe, []byte("vesper doctor\n"), store.FileMode); err != nil {
		return Check{
			Name:   "data",
			Status: Fail,
			Detail: fmt.Sprintf("%s is not writable: %v (check the owner and the VESPER_UID the container runs as)", dir, err),
		}, false
	}
	if err := os.Remove(probe); err != nil {
		return Check{
			Name:   "data",
			Status: Fail,
			Detail: fmt.Sprintf("could write to %s but not remove the probe file: %v", dir, err),
		}, false
	}
	return Check{
		Name:   "data",
		Status: OK,
		Detail: fmt.Sprintf("%s, mode %04o, writable", dir, info.Mode().Perm()),
	}, true
}

func checkDatabase(ctx context.Context, dir string, dirOK bool) (Check, *store.Store) {
	if !dirOK {
		return Check{Name: "database", Status: Fail, Detail: "not checked: the data directory is unusable"}, nil
	}
	path := filepath.Join(dir, store.Name)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Check{
			Name:   "database",
			Status: Warn,
			Detail: fmt.Sprintf("%s does not exist yet; the server creates and migrates it on its next start", path),
		}, nil
	}
	if err != nil {
		return Check{Name: "database", Status: Fail, Detail: fmt.Sprintf("%s: %v", path, err)}, nil
	}

	// Read-only: doctor reports the schema it found, and never migrates the database it was asked to inspect.
	s, err := store.OpenReadOnly(ctx, dir)
	if err != nil {
		return Check{Name: "database", Status: Fail, Detail: fmt.Sprintf("%s: %v", path, err)}, nil
	}
	if checkErr := s.QuickCheck(ctx); checkErr != nil {
		return Check{Name: "database", Status: Fail, Detail: fmt.Sprintf("%s is damaged: %v", path, checkErr)}, s
	}
	applied, known, err := s.SchemaVersion(ctx)
	if err != nil {
		return Check{Name: "database", Status: Fail, Detail: fmt.Sprintf("%s: %v", path, err)}, s
	}
	mode := info.Mode().Perm()
	journal, journalErr := s.JournalMode(ctx)
	journalText := strings.ToLower(journal)
	if journalErr != nil {
		journalText = "unreadable"
	}
	detail := fmt.Sprintf("%s, schema %d of %d, %s, quick_check ok, mode %04o", path, applied, known, journalText, mode)

	switch {
	case applied > known:
		return Check{
			Name:   "database",
			Status: Fail,
			Detail: fmt.Sprintf("%s has schema %d, this build knows %d: it was written by a newer Vesper, so this build refuses to use it", path, applied, known),
		}, s
	case applied < known:
		return Check{
			Name:   "database",
			Status: Fail,
			Detail: fmt.Sprintf("%s is at schema %d and this build has %d: start the server once to apply the rest", path, applied, known),
		}, s
	case journalErr != nil:
		// Not knowing the journal mode is not a reason to fail a database that passed quick_check.
		return Check{
			Name:   "database",
			Status: Warn,
			Detail: detail + fmt.Sprintf("; journal mode not read: %v", journalErr),
		}, s
	case journalText != "wal":
		// Two things land here and the report should not guess which: a filesystem that cannot do WAL falls
		// back on every open, and a database copied or restored from elsewhere keeps the mode it arrived with
		// until the server opens it. Both work, both are slower under a reader and a writer, so this is a
		// warning rather than a failure, and the mode itself is already in the detail.
		return Check{
			Name:   "database",
			Status: Warn,
			Detail: detail + "; not wal: either the filesystem under the data directory cannot do it, or the server has not opened this database since it arrived",
		}, s
	case mode != store.FileMode:
		return Check{
			Name:   "database",
			Status: Warn,
			Detail: detail + "; the mode is not 0600, and the library is private",
		}, s
	}
	return Check{Name: "database", Status: OK, Detail: detail}, s
}

// FreeBytes is how much space is available to this user on the drive holding dir. It is exported for tests
// and for any future caller that wants to size a working set; the disk check uses it.
func FreeBytes(dir string) (int64, error) { return freeBytes(dir) }

func checkDisk(dir string, dirOK bool, minFree int64) Check {
	if !dirOK {
		return Check{Name: "disk", Status: Fail, Detail: "not measured: the data directory is unusable"}
	}
	free, err := freeBytes(dir)
	if err != nil {
		// Not knowing is not the same as being full, and failing here would be a lie about a disk that may
		// be fine. It is a warning with the reason.
		return Check{Name: "disk", Status: Warn, Detail: fmt.Sprintf("free space not measured: %v", err)}
	}
	switch {
	case free < minFree/8:
		return Check{
			Name:   "disk",
			Status: Fail,
			Detail: fmt.Sprintf("%s free on %s, far below the %s working-set floor", human.Bytes(free), dir, human.Bytes(minFree)),
		}
	case free < minFree:
		return Check{
			Name:   "disk",
			Status: Warn,
			Detail: fmt.Sprintf("%s free on %s, below the %s floor", human.Bytes(free), dir, human.Bytes(minFree)),
		}
	}
	return Check{Name: "disk", Status: OK, Detail: fmt.Sprintf("%s free on %s", human.Bytes(free), dir)}
}

// checkConfig reports presence, never a value. Nothing reads these at stage 3, so a missing one is not a
// failure; an empty one is a warning, because it means someone created the line and left it blank.
func checkConfig(env map[string]string) Check {
	names := append([]string{}, secretVars...)
	names = append(names, tokenNames(env)...)

	var parts []string
	status := OK
	for _, name := range names {
		value, ok := env[name]
		switch {
		case !ok && name == voiceBoxVar:
			// The one variable something reads today. Without it the library still opens and reads, but nothing
			// can be narrated, which is worth a warning and not a failure: the box may be read-only on purpose.
			parts = append(parts, name+" missing (no voice box, so nothing can be narrated)")
			if status == OK {
				status = Warn
			}
		case !ok && name == "VESPER_TTS_KEY":
			parts = append(parts, name+" missing (optional: no key is sent to the voice boxes)")
		case !ok:
			parts = append(parts, name+" missing (not used yet)")
		case strings.TrimSpace(value) == "":
			parts = append(parts, name+" empty")
			if status == OK {
				status = Warn
			}
		default:
			parts = append(parts, name+" present")
		}
	}
	return Check{Name: "config", Status: status, Detail: strings.Join(parts, "; ")}
}

// tokenNames finds the per-consumer bearer tokens, which are named per consumer and cannot be listed as
// constants. Their values are never read beyond "is it blank".
func tokenNames(env map[string]string) []string {
	var names []string
	for name := range env {
		if strings.HasPrefix(name, "VESPER_TOKEN_") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Report is the whole thing as text, one line per check, aligned. A check that failed says what to do about
// it in its Detail, because a report that only names the problem is half a report.
func Report(version, dataDir string, checks []Check) string {
	var b strings.Builder
	fmt.Fprintf(&b, "vesper doctor %s (data: %s)\n", version, dataDir)
	for _, c := range checks {
		fmt.Fprintf(&b, "%-5s %-9s %s\n", c.Status, c.Name, c.Detail)
	}
	ok, warn, fail := count(checks)
	fmt.Fprintf(&b, "%d checks: %d ok, %d warn, %d failed\n", len(checks), ok, warn, fail)
	return b.String()
}

func count(checks []Check) (ok, warn, fail int) {
	for _, c := range checks {
		switch c.Status {
		case OK:
			ok++
		case Warn:
			warn++
		case Fail:
			fail++
		}
	}
	return ok, warn, fail
}
