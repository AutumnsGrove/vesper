package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/version"
)

func TestVersionPrintsTheBuildStamp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("run(version): %v", err)
	}
	if got, want := strings.TrimSpace(stdout.String()), version.Version; got != want {
		t.Errorf("version = %q, want %q", got, want)
	}
}

// TestFlagsAfterTheCommandAreParsed is the regression test for a real bug: flag.Parse stops at the first
// non-flag argument, so taking the command out after parsing left every flag after it invisible and
// `vesper serve -addr 0.0.0.0:9000` quietly listened on the default loopback address instead.
func TestFlagsAfterTheCommandAreParsed(t *testing.T) {
	inv, err := parseInvocation([]string{"serve", "-addr", "0.0.0.0:18912"}, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.command != commandServe {
		t.Errorf("command = %q, want %q", inv.command, commandServe)
	}
	if inv.addr != "0.0.0.0:18912" {
		t.Fatalf("addr = %q, want the address the operator typed", inv.addr)
	}
}

func TestBareInvocationServesOnTheDefault(t *testing.T) {
	inv, err := parseInvocation(nil, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.command != commandServe || inv.addr != defaultAddr {
		t.Errorf("invocation = %+v, want serve on %s", inv, defaultAddr)
	}
}

func TestFlagsBeforeTheCommandAreParsed(t *testing.T) {
	inv, err := parseInvocation([]string{"-addr", "127.0.0.1:8913"}, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.command != commandServe || inv.addr != "127.0.0.1:8913" {
		t.Errorf("invocation = %+v, want serve on 127.0.0.1:8913", inv)
	}
}

func TestUnexpectedArgumentIsAnError(t *testing.T) {
	for _, args := range [][]string{
		{"serve", "extra"},
		{"serve", "extra", "-addr", "127.0.0.1:8914"},
		{"version", "extra"},
	} {
		_, err := parseInvocation(args, io.Discard)
		if err == nil {
			t.Errorf("parseInvocation(%q) = nil error, want the extra argument refused", args)
			continue
		}
		if !strings.Contains(err.Error(), "extra") {
			t.Errorf("parseInvocation(%q) error = %q, want it to name the argument", args, err)
		}
	}
}

func TestHealthcheckIsACommandWithTheServersAddress(t *testing.T) {
	inv, err := parseInvocation([]string{"healthcheck", "-addr", "127.0.0.1:8915"}, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.command != commandHealthcheck || inv.addr != "127.0.0.1:8915" {
		t.Errorf("invocation = %+v, want healthcheck on 127.0.0.1:8915", inv)
	}
}

// TestHealthcheckExitsNonZeroWhenNothingAnswers is what makes it usable as a container HEALTHCHECK: a
// process that is not listening has to be a failure the runtime can see, not a message it can ignore.
func TestHealthcheckExitsNonZeroWhenNothingAnswers(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := run([]string{"healthcheck", "-addr", addr}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatalf("run(healthcheck -addr %s) = nil, want a failure", addr)
	}
}

func TestHelpIsNotAFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if err := run([]string{"--help"}, &stdout, &stderr); err != nil {
		t.Fatalf("run(--help) = %v, want nil", err)
	}
	if !strings.Contains(stderr.String(), "usage: vesper") {
		t.Errorf("stderr = %q, want the usage text", stderr.String())
	}
}

func TestUnknownCommandIsAnError(t *testing.T) {
	err := run([]string{"synthesise"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run(synthesise) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "synthesise") {
		t.Errorf("error = %q, want it to name the unknown command", err)
	}
}

func TestNonLoopbackAddressIsRefused(t *testing.T) {
	// The point is that the refusal happens before a socket exists. If it did not, this test would hang
	// rather than fail, which is a worse way to learn that 0.0.0.0 got through.
	for _, addr := range []string{"0.0.0.0:8900", ":8900", "10.0.0.5:8900", "[::]:8900"} {
		if err := checkLoopback(addr); err == nil {
			t.Errorf("checkLoopback(%q) = nil, want a refusal", addr)
		}
	}
}

func TestLoopbackAddressesAreAccepted(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8900", "localhost:8900", "[::1]:8900", "127.0.0.2:9000"} {
		if err := checkLoopback(addr); err != nil {
			t.Errorf("checkLoopback(%q) = %v, want nil", addr, err)
		}
	}
}

func TestMalformedAddressNamesItself(t *testing.T) {
	err := checkLoopback("8900")
	if err == nil {
		t.Fatal("checkLoopback(8900) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "8900") {
		t.Errorf("error = %q, want it to include the address", err)
	}
}

// TestSnapshotWritesThePathTheWatcherRestores is the contract between the two halves of an update: the watcher
// runs `vesper snapshot` and then restores data/backups/pre-update.db by name.
func TestSnapshotWritesThePathTheWatcherRestores(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var stdout, stderr bytes.Buffer

	if err := run([]string{"snapshot", "-data", dir}, &stdout, &stderr); err != nil {
		t.Fatalf("run(snapshot): %v\n%s", err, stderr.String())
	}

	path := filepath.Join(dir, "backups", "pre-update.db")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("snapshot file: %v", err)
	}
	if info.Size() == 0 {
		t.Error("snapshot is empty")
	}
	if !strings.Contains(stdout.String(), "snapshot:") || !strings.Contains(stdout.String(), path) {
		t.Errorf("stdout = %q, want the path and the size", stdout.String())
	}
}

// TestDataDirComesFromTheEnvironment covers the container, where the variable is set in docker-compose.yml and
// nobody types a flag.
func TestDataDirComesFromTheEnvironment(t *testing.T) {
	t.Setenv("VESPER_DATA_DIR", "/data")
	inv, err := parseInvocation(nil, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.dataDir != "/data" {
		t.Errorf("dataDir = %q, want /data from VESPER_DATA_DIR", inv.dataDir)
	}

	// A flag still wins, which is what makes `make run` on a checkout possible.
	inv, err = parseInvocation([]string{"-data", "./tmpdata"}, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.dataDir != "./tmpdata" {
		t.Errorf("dataDir = %q, want the flag's value", inv.dataDir)
	}
}

// TestDoctorPassesOnAWorkingInstall and fails with a non-zero status on a missing directory, because the
// command's exit code is what a shell and the operator's habit both read.
func TestDoctorPassesOnAWorkingInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"snapshot", "-data", dir}, &stdout, &stderr); err != nil {
		t.Fatalf("prepare install: %v", err)
	}

	stdout.Reset()
	if err := run([]string{"doctor", "-data", dir}, &stdout, &stderr); err != nil {
		t.Fatalf("run(doctor): %v\n%s", err, stdout.String())
	}
	for _, want := range []string{"vesper doctor", "ok    build", "ok    data", "ok    database", "ok    disk"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("doctor output missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestDoctorFailsOnAMissingInstall(t *testing.T) {
	var stdout bytes.Buffer
	err := run([]string{"doctor", "-data", filepath.Join(t.TempDir(), "absent")}, &stdout, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run(doctor) = nil for a missing data directory")
	}
	if !errors.Is(err, errChecksFailed) {
		t.Errorf("error = %v, want errChecksFailed", err)
	}
	if !strings.Contains(stdout.String(), "fail  data") {
		t.Errorf("output = %q, want a failed data check", stdout.String())
	}
}

// TestSnapshotOutWritesWhereTheBackupAsks is the other half of the same contract: the nightly backup must
// not write into data/backups/pre-update.db, because the watcher treats that file existing as proof that
// *its* snapshot command ran, and a rollback would then restore a backup rather than a pre-update copy.
func TestSnapshotOutWritesWhereTheBackupAsks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var stdout, stderr bytes.Buffer

	if err := run([]string{"snapshot", "-data", dir, "-out", "backups/nightly.db"}, &stdout, &stderr); err != nil {
		t.Fatalf("run(snapshot -out): %v\n%s", err, stderr.String())
	}

	if _, err := os.Stat(filepath.Join(dir, "backups", "nightly.db")); err != nil {
		t.Fatalf("nightly snapshot: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups", "pre-update.db")); !os.IsNotExist(err) {
		t.Errorf("pre-update.db exists (%v), want the -out path only", err)
	}
}

// TestSnapshotOutStaysInsideTheDataDirectory refuses the flag values that would write outside the data
// directory, which is the one thing an operator-supplied path can do that a default cannot.
func TestSnapshotOutStaysInsideTheDataDirectory(t *testing.T) {
	for _, out := range []string{"", "/tmp/elsewhere.db", "../elsewhere.db", "backups/../../elsewhere.db"} {
		inv, err := parseInvocation([]string{"snapshot", "-out", out}, io.Discard)
		if err == nil {
			t.Errorf("-out %q was accepted as %q, want an error", out, inv.snapshotOut)
			continue
		}
		if !strings.Contains(err.Error(), "-out") {
			t.Errorf("-out %q: error %q does not name the flag", out, err)
		}
	}
}

// TestSnapshotOutDefaultsToTheWatchersName keeps the flag from quietly changing what the update watcher
// restores: with no -out, the path is exactly the one store.SnapshotName names.
func TestSnapshotOutDefaultsToTheWatchersName(t *testing.T) {
	inv, err := parseInvocation([]string{"snapshot"}, io.Discard)
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if inv.snapshotOut != store.SnapshotName {
		t.Errorf("snapshotOut = %q, want %q", inv.snapshotOut, store.SnapshotName)
	}
}

func TestTheVoiceChainFollowsTheOrderOfTheAddresses(t *testing.T) {
	chain, err := voiceChain(map[string]string{
		"VESPER_TTS_URL": " https://air.example.ts.net:8880 , ,https://mini.example.ts.net:8880/ ",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, status := range chain.Statuses() {
		names = append(names, status.Name)
	}
	if got := strings.Join(names, ","); got != "air.example.ts.net:8880,mini.example.ts.net:8880" {
		t.Errorf("chain order = %s, want the order the operator wrote, blanks skipped", got)
	}
}

func TestNoVoiceAddressIsAnEmptyChainAndABadOneIsAnError(t *testing.T) {
	for _, env := range []map[string]string{{}, {"VESPER_TTS_URL": ""}, {"VESPER_TTS_URL": " , "}} {
		chain, err := voiceChain(env, nil)
		if err != nil || chain.Len() != 0 {
			t.Errorf("voiceChain(%v) = %d entries, %v; want an empty chain and no error", env, chain.Len(), err)
		}
	}
	_, err := voiceChain(map[string]string{"VESPER_TTS_URL": "https://ok.example:8880,not-an-address"}, nil)
	if err == nil || !strings.Contains(err.Error(), "VESPER_TTS_URL") {
		t.Errorf("a malformed address gave %v, want an error naming the variable", err)
	}
}
