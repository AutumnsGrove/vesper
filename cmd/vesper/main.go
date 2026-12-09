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
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/AutumnsGrove/vesper/internal/serve"
	"github.com/AutumnsGrove/vesper/internal/version"
)

// defaultAddr is loopback, not 0.0.0.0. Vesper is a private reading library behind tailscale serve;
// the only way in is the tailnet, and the process itself listens nowhere else.
const defaultAddr = "127.0.0.1:8900"

// The commands. serve is the default, because a bare `vesper` is what a systemd unit will run.
const (
	commandServe       = "serve"
	commandVersion     = "version"
	commandHealthcheck = "healthcheck"
)

// invocation is what the arguments asked for, once they have been read.
type invocation struct {
	command string
	addr    string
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
	case commandServe:
		return serveUntilInterrupted(inv.addr, stderr)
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
	if err := flags.Parse(rest); err != nil {
		return invocation{}, err
	}
	if extra := flags.Args(); len(extra) > 0 {
		return invocation{}, fmt.Errorf("unexpected argument %q after %s", extra[0], inv.command)
	}
	return inv, nil
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: vesper [serve] [-addr 127.0.0.1:8900]")
	fmt.Fprintln(w, "       vesper healthcheck [-addr 127.0.0.1:8900]")
	fmt.Fprintln(w, "       vesper version")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  serve        parse, queue, store and serve (the default)")
	fmt.Fprintln(w, "  healthcheck  ask a running Vesper for /healthz; exit non-zero if it does not answer")
	fmt.Fprintln(w, "  version      print the build stamp and exit")
}

func serveUntilInterrupted(addr string, stderr io.Writer) error {
	if err := checkLoopback(addr); err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve.Run(ctx, addr, serve.Options{Version: version.Version, Logger: logger})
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
