// Command vesper is the whole service: one binary, the frontend inside it, SQLite beside it. It parses,
// chunks, queues, stores and serves. Synthesis happens on a voice box over the tailnet or at a provider,
// never in this process (PLAN.md, "The shape").
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/AutumnsGrove/vesper/internal/doctor"
	"github.com/AutumnsGrove/vesper/internal/human"
	"github.com/AutumnsGrove/vesper/internal/ingest"
	"github.com/AutumnsGrove/vesper/internal/narrate"
	"github.com/AutumnsGrove/vesper/internal/serve"
	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/version"
	"github.com/AutumnsGrove/vesper/internal/voice"
)

// defaultAddr is loopback, not 0.0.0.0. Vesper is a private reading library behind tailscale serve;
// the only way in is the tailnet, and the process itself listens nowhere else.
const defaultAddr = "127.0.0.1:8900"

// The commands. serve is the default, because a bare `vesper` is what a systemd unit will run.
const (
	commandServe       = "serve"
	commandVersion     = "version"
	commandHealthcheck = "healthcheck"
	commandSnapshot    = "snapshot"
	commandDoctor      = "doctor"
)

// defaultDataDir is where the database and audio live when VESPER_DATA_DIR says nothing. The container sets
// it to /data; a checkout gets ./data, which is the same folder the compose file mounts.
const defaultDataDir = "data"

// errChecksFailed ends the doctor command with a non-zero status without printing a second, redundant line:
// the report above the exit is the answer.
var errChecksFailed = errors.New("doctor: one or more checks failed, see the report above")

// invocation is what the arguments asked for, once they have been read.
type invocation struct {
	command string
	addr    string
	dataDir string
	// snapshotOut is the file `vesper snapshot` writes, relative to the data directory. The update
	// watcher restores store.SnapshotName by name, so that stays the default; the nightly backup asks
	// for its own file rather than writing into the name a rollback depends on.
	snapshotOut string
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "vesper:", err)
		os.Exit(1)
	}
}

// run is main without the exit, so the command's own behaviour is testable.
func run(args []string, stdout, stderr io.Writer) error {
	inv, err := parseInvocation(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		// -h and --help printed the usage and asked not to go on. That is a success, not a failure.
		return nil
	}
	if err != nil {
		return err
	}

	switch inv.command {
	case commandVersion:
		fmt.Fprintln(stdout, version.Version)
		return nil
	case commandHealthcheck:
		// The container's HEALTHCHECK: distroless has no shell or curl, so the binary probes itself
		// (Dockerfile, docs/BUILD.md).
		return serve.Probe(context.Background(), inv.addr)
	case commandSnapshot:
		return snapshot(context.Background(), inv.dataDir, inv.snapshotOut, stdout)
	case commandDoctor:
		return runDoctor(context.Background(), inv.dataDir, stdout)
	case commandServe:
		return serveUntilInterrupted(inv.addr, inv.dataDir, stderr)
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", inv.command)
	}
}

// parseInvocation reads the command and its flags. The command is taken off the front before the flags
// are parsed, because flag.Parse stops at the first non-flag argument: leaving it in the list makes every
// flag after it invisible, so `vesper serve -addr 0.0.0.0:9000` would quietly listen on the default.
// Leftover positional arguments are an error for the same reason, rather than something to ignore.
func parseInvocation(args []string, stderr io.Writer) (invocation, error) {
	inv := invocation{command: commandServe}
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		inv.command, rest = args[0], args[1:]
	}

	flags := flag.NewFlagSet("vesper", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { usage(stderr) }
	flags.StringVar(&inv.addr, "addr", defaultAddr, "loopback address to listen on")
	defaultDir := os.Getenv("VESPER_DATA_DIR")
	if defaultDir == "" {
		defaultDir = defaultDataDir
	}
	flags.StringVar(&inv.dataDir, "data", defaultDir, "directory holding the database (or VESPER_DATA_DIR)")
	flags.StringVar(&inv.snapshotOut, "out", store.SnapshotName, "file `vesper snapshot` writes, relative to -data")
	if err := flags.Parse(rest); err != nil {
		return invocation{}, err
	}
	if extra := flags.Args(); len(extra) > 0 {
		return invocation{}, fmt.Errorf("unexpected argument %q after %s", extra[0], inv.command)
	}
	if inv.command == commandSnapshot {
		out, err := cleanSnapshotOut(inv.snapshotOut)
		if err != nil {
			return invocation{}, err
		}
		inv.snapshotOut = out
	}
	return inv, nil
}

// cleanSnapshotOut keeps -out inside the data directory. A backup file that landed somewhere else would
// either overwrite something the app owns or be invisible to the restore that expects it, and both are
// worse than refusing the flag.
func cleanSnapshotOut(out string) (string, error) {
	cleaned := filepath.Clean(out)
	if out == "" || filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("snapshot: -out must be a path inside the data directory, got %q", out)
	}
	return cleaned, nil
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: vesper [serve] [-addr 127.0.0.1:8900] [-data DIR]")
	fmt.Fprintln(w, "       vesper healthcheck [-addr 127.0.0.1:8900]")
	fmt.Fprintln(w, "       vesper snapshot [-data DIR] [-out FILE]")
	fmt.Fprintln(w, "       vesper doctor [-data DIR]")
	fmt.Fprintln(w, "       vesper version")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  serve        parse, queue, store and serve (the default)")
	fmt.Fprintln(w, "  healthcheck  ask a running Vesper for /healthz; exit non-zero if it does not answer")
	fmt.Fprintln(w, "  snapshot     write a consistent copy of the database to data/backups/pre-update.db, or to -out")
	fmt.Fprintln(w, "  doctor       report on the data directory, the database, the disk and the config, then exit")
	fmt.Fprintln(w, "  version      print the build stamp and exit")
}

func serveUntilInterrupted(addr, dataDir string, stderr io.Writer) error {
	if err := checkLoopback(addr); err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Migrations run before the listener opens, so the app never answers a request with half a schema. A
	// database that cannot be opened or migrated is a failed start, which is what the container's health check
	// reports and what makes the update watcher roll back.
	db, err := store.Open(ctx, dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	applied, known, err := db.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	logger.Info("schema ready", "path", db.Path(), "version", applied, "of", known)

	chain, err := voiceChain(environ(), logger)
	if err != nil {
		return err
	}
	if chain.Len() == 0 {
		logger.Warn("no voice box is configured, so nothing can be narrated: set VESPER_TTS_URL (docs/INSTALL.md)")
	}
	svc := narrate.New(narrate.Config{Store: db, Speaker: chain, DataDir: dataDir, Logger: logger})

	// The workers stop with the server, whichever of the two ends first, and the database is not closed until
	// they have: a job writing its progress into a closed database is a lost update and a noisy log.
	workCtx, stopWork := context.WithCancel(ctx)
	workers := make(chan struct{})
	go func() {
		defer close(workers)
		_ = svc.Run(workCtx)
	}()
	err = serve.Run(ctx, addr, serve.Options{
		Version: version.Version,
		Logger:  logger,
		API:     &serve.API{Store: db, Narrate: svc, Voices: chain, Logger: logger, Fetch: ingest.NewFetcher()},
	})
	stopWork()
	<-workers
	return err
}

// voiceChain builds the chain from VESPER_TTS_URL, one voice box address or several separated by commas, in
// the order they are tried. An empty or unset variable is an empty chain, not an error: the library is still
// worth opening, and doctor and the log both say what is missing. A malformed address is an error, because
// it would otherwise be skipped at the moment a book is waiting on it.
func voiceChain(env map[string]string, logger *slog.Logger) (*voice.Chain, error) {
	var drivers []voice.Driver
	for _, address := range strings.Split(env["VESPER_TTS_URL"], ",") {
		if strings.TrimSpace(address) == "" {
			continue
		}
		box, err := voice.NewBox(address, env["VESPER_TTS_KEY"], &http.Client{})
		if err != nil {
			return nil, fmt.Errorf("VESPER_TTS_URL: %w", err)
		}
		drivers = append(drivers, box)
	}
	return voice.NewChain(drivers, voice.Options{Logger: logger}), nil
}

// snapshot is the subcommand the update watcher calls before it replaces the image. It writes
// data/backups/pre-update.db and prints the size, so the watcher's log and the operator's eye agree.
func snapshot(ctx context.Context, dataDir, out string, stdout io.Writer) error {
	db, err := store.Open(ctx, dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	path := filepath.Join(dataDir, out)
	size, err := db.Snapshot(ctx, path)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "snapshot: %s written to %s\n", human.Bytes(size), path)
	return nil
}

// runDoctor reports on the installation and exits non-zero if anything failed. It never repairs: the fix is
// printed in the check's detail.
func runDoctor(ctx context.Context, dataDir string, stdout io.Writer) error {
	checks, err := doctor.Run(ctx, doctor.Options{
		Version: version.Version,
		DataDir: dataDir,
		Env:     environ(),
	})
	if err != nil {
		return err
	}
	fmt.Fprint(stdout, doctor.Report(version.Version, dataDir, checks))
	if doctor.Failed(checks) {
		return errChecksFailed
	}
	return nil
}

func environ() map[string]string {
	env := make(map[string]string, len(os.Environ()))
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		env[name] = value
	}
	return env
}

// checkLoopback refuses to listen on anything a network can reach. A typo that turns 127.0.0.1 into
// 0.0.0.0 would put an unauthenticated private library on whatever wifi the box is joined to, so the
// invariant is enforced at the process boundary rather than trusted to the install instructions.
func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	// SplitHostPort strips the brackets from an IPv6 literal such as [::1]:8900.
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("address %q is not loopback: Vesper listens on 127.0.0.1 only", addr)
	}
	return nil
}
