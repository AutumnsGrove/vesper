package doctor_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/doctor"
	"github.com/AutumnsGrove/vesper/internal/store"
)

// newInstall creates a data directory with a migrated database, the state a working box is in.
func newInstall(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	s, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return dir
}

func bumpUserVersion(t *testing.T, path string, version int) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(context.Background(), "PRAGMA user_version = "+strconv.Itoa(version))
	return err
}

func byName(t *testing.T, checks []doctor.Check, name string) doctor.Check {
	t.Helper()
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no check named %q in %v", name, checks)
	return doctor.Check{}
}

func run(t *testing.T, opts doctor.Options) []doctor.Check {
	t.Helper()
	checks, err := doctor.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return checks
}

// TestAWorkingInstallIsAllGreen is the gate: the state a fresh `deploy/install.sh` plus one start leaves
// behind must pass, or doctor is describing a problem that is not there.
func TestAWorkingInstallIsAllGreen(t *testing.T) {
	dir := newInstall(t)
	checks := run(t, doctor.Options{
		Version:      "r1.abc1234",
		DataDir:      dir,
		Env:          map[string]string{"VESPER_TTS_URL": "https://voicebox.invalid:8880"},
		MinFreeBytes: 1,
	})
	if doctor.Failed(checks) {
		t.Fatalf("a fresh install failed: %v", checks)
	}
	for _, c := range checks {
		if c.Status != doctor.OK {
			t.Errorf("%s is %s: %s", c.Name, c.Status, c.Detail)
		}
	}
	// Every check names itself, which is the stage's gate: doctor names each check on the box.
	for _, name := range []string{"build", "data", "database", "disk", "config"} {
		if got := byName(t, checks, name); got.Detail == "" {
			t.Errorf("check %q has no detail", name)
		}
	}
}

func TestNoDataDirectoryFails(t *testing.T) {
	checks := run(t, doctor.Options{Version: "dev", DataDir: "", MinFreeBytes: 1})
	if !doctor.Failed(checks) {
		t.Fatal("an unset data directory passed")
	}
	data := byName(t, checks, "data")
	if !strings.Contains(data.Detail, "VESPER_DATA_DIR") {
		t.Errorf("data detail %q does not name the variable to set", data.Detail)
	}
}

func TestMissingDatabaseIsAWarningNotAFailure(t *testing.T) {
	dir := t.TempDir()
	checks := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: 1})
	if doctor.Failed(checks) {
		t.Fatalf("an empty data directory failed: %v", checks)
	}
	db := byName(t, checks, "database")
	if db.Status != doctor.Warn {
		t.Errorf("missing database is %s, want warn", db.Status)
	}
	if !strings.Contains(db.Detail, "next start") {
		t.Errorf("detail %q does not say the server creates it", db.Detail)
	}
	// doctor reports; it does not create or migrate.
	if _, err := os.Stat(filepath.Join(dir, store.Name)); !os.IsNotExist(err) {
		t.Error("doctor created a database")
	}
}

func TestNewerSchemaFails(t *testing.T) {
	dir := newInstall(t)
	// A newer build has been here: the recorded version is ahead of what this one knows.
	if err := bumpUserVersion(t, filepath.Join(dir, store.Name), 99); err != nil {
		t.Fatalf("bump user_version: %v", err)
	}

	checks := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: 1})
	if !doctor.Failed(checks) {
		t.Fatal("a database from a newer build passed")
	}
	db := byName(t, checks, "database")
	if !strings.Contains(db.Detail, "newer") {
		t.Errorf("detail %q does not say the database is newer", db.Detail)
	}
}

func TestDiskFloorWarnsThenFails(t *testing.T) {
	dir := newInstall(t)
	free, err := doctor.FreeBytes(dir)
	if err != nil {
		t.Skipf("free space is not measured here: %v", err)
	}

	// A floor twice the free space is below it but not catastrophically: a warning.
	warn := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: free * 2})
	if doctor.Failed(warn) {
		t.Fatalf("a floor of twice the free space failed: %v", warn)
	}
	if got := byName(t, warn, "disk"); got.Status != doctor.Warn || !strings.Contains(got.Detail, "floor") {
		t.Errorf("disk below the floor = %s %q, want warn naming the floor", got.Status, got.Detail)
	}

	// Eight times the free space is under the floor's eighth: a failure.
	fail := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: free * 16})
	if !doctor.Failed(fail) {
		t.Fatalf("a floor of sixteen times the free space passed: %v", fail)
	}
}

// TestSecretsAreReportedButNeverPrinted is the one that matters for a public repository: a report pasted into
// an issue must not carry a key.
func TestSecretsAreReportedButNeverPrinted(t *testing.T) {
	dir := newInstall(t)
	const secret = "sk-live-do-not-print-0000"
	checks := run(t, doctor.Options{
		Version:      "dev",
		DataDir:      dir,
		MinFreeBytes: 1,
		Env: map[string]string{
			"VESPER_TTS_URL":        "https://voicebox.invalid:8880",
			"VESPER_TTS_KEY":        secret,
			"VESPER_OPENROUTER_KEY": "",
			"VESPER_TOKEN_HARBOR":   secret,
			"VESPER_SOMETHING_ELSE": "not a secret",
		},
	})
	report := doctor.Report("dev", dir, checks)
	if strings.Contains(report, secret) {
		t.Fatal("the report printed a secret value")
	}
	config := byName(t, checks, "config")
	if config.Status != doctor.Warn {
		t.Errorf("an empty secret is %s, want warn", config.Status)
	}
	for _, want := range []string{
		"VESPER_TTS_URL present",
		"VESPER_TTS_KEY present",
		"VESPER_OPENROUTER_KEY empty",
		"VESPER_TOKEN_HARBOR present",
	} {
		if !strings.Contains(config.Detail, want) {
			t.Errorf("config detail %q does not contain %q", config.Detail, want)
		}
	}
	if strings.Contains(config.Detail, "VESPER_SOMETHING_ELSE") {
		t.Error("config reported a variable it does not own")
	}
}

// TestReportCounts checks the summary line the operator reads first.
func TestReportCounts(t *testing.T) {
	dir := newInstall(t)
	checks := run(t, doctor.Options{
		Version: "r9.test", DataDir: dir, MinFreeBytes: 1,
		Env: map[string]string{"VESPER_TTS_URL": "https://voicebox.invalid:8880"},
	})
	report := doctor.Report("r9.test", dir, checks)
	if !strings.Contains(report, "vesper doctor r9.test (data: "+dir+")") {
		t.Errorf("report header missing: %q", report)
	}
	if !strings.Contains(report, "5 checks: 5 ok, 0 warn, 0 failed") {
		t.Errorf("summary line missing or wrong: %q", report)
	}
}

// TestDatabaseCheckReportsTheJournalMode is the regression test for a check that was documented and written but
// never reported: a WAL fallback on a filesystem that cannot support it is exactly what the gate should surface,
// and a detail without the mode in it cannot surface anything.
func TestDatabaseCheckReportsTheJournalMode(t *testing.T) {
	dir := newInstall(t)
	checks := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: 1})
	detail := byName(t, checks, "database").Detail
	if !strings.Contains(detail, "wal") {
		t.Errorf("database detail %q does not name the journal mode", detail)
	}
	if !strings.Contains(detail, "quick_check ok") {
		t.Errorf("database detail %q does not name the structural check", detail)
	}
}

// TestNonWALDatabaseWarns is the branch the report needed: a database that works but is not in WAL must come
// back as a warning naming the mode, not as a failure and not silently.
func TestNonWALDatabaseWarns(t *testing.T) {
	dir := newInstall(t)
	makeNonWAL(t, filepath.Join(dir, store.Name))

	checks := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: 1})
	if doctor.Failed(checks) {
		t.Fatalf("a database that is not in WAL failed: %v", checks)
	}
	db := byName(t, checks, "database")
	if db.Status != doctor.Warn {
		t.Errorf("non-WAL database is %s, want warn", db.Status)
	}
	if !strings.Contains(db.Detail, "not wal") {
		t.Errorf("detail %q does not say the mode is not wal", db.Detail)
	}
	if !strings.Contains(db.Detail, "delete") {
		t.Errorf("detail %q does not report the mode it found", db.Detail)
	}
}

// makeNonWAL switches a migrated database back to SQLite's default journal mode, which is what a copy made by
// something other than this server carries.
func makeNonWAL(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open for journal switch: %v", err)
	}
	defer func() { _ = db.Close() }()
	var mode string
	if err := db.QueryRowContext(context.Background(), "PRAGMA journal_mode = DELETE").Scan(&mode); err != nil {
		t.Fatalf("switch journal mode: %v", err)
	}
	if !strings.EqualFold(mode, "delete") {
		t.Fatalf("journal mode after switch = %q, want delete", mode)
	}
}

// TestNoVoiceBoxIsAWarningNotAFailure: the library opens and reads without one, so the box is not broken, but
// an operator who forgot the address should be told what it costs them rather than find out at the player.
func TestNoVoiceBoxIsAWarningNotAFailure(t *testing.T) {
	dir := newInstall(t)
	checks := run(t, doctor.Options{Version: "dev", DataDir: dir, MinFreeBytes: 1, Env: map[string]string{}})

	if doctor.Failed(checks) {
		t.Fatalf("a missing voice box failed the install: %v", checks)
	}
	config := byName(t, checks, "config")
	if config.Status != doctor.Warn {
		t.Errorf("config is %s, want warn", config.Status)
	}
	for _, want := range []string{"VESPER_TTS_URL missing", "nothing can be narrated", "VESPER_TTS_KEY missing (optional"} {
		if !strings.Contains(config.Detail, want) {
			t.Errorf("config detail %q does not contain %q", config.Detail, want)
		}
	}
}
