// Command vesper is the whole service: one binary, the frontend inside it, SQLite beside it. It parses,
// chunks, queues, stores and serves. Synthesis happens on a voice box over the tailnet or at a provider,
// never in this process (PLAN.md, "The shape").
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/AutumnsGrove/vesper/internal/serve"
	"github.com/AutumnsGrove/vesper/internal/version"
)

// defaultAddr is loopback, not 0.0.0.0. Vesper is a private reading library behind tailscale serve;
// the only way in is the tailnet, and the process itself listens nowhere else.
const defaultAddr = "127.0.0.1:8900"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "vesper:", err)
		os.Exit(1)
	}
}

// run is main without the exit, so the command's own behaviour is testable.
func run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("vesper", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", defaultAddr, "loopback address to listen on")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "usage: vesper [serve] [-addr 127.0.0.1:8900]")
		fmt.Fprintln(stderr, "       vesper version")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "commands:")
		fmt.Fprintln(stderr, "  serve    parse, queue, store and serve (the default)")
		fmt.Fprintln(stderr, "  version  print the build stamp and exit")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}

	switch command := flags.Arg(0); command {
	case "version":
		fmt.Fprintln(stdout, version.Version)
		return nil
	case "", "serve":
		return serveUntilInterrupted(*addr, stderr)
	default:
		flags.Usage()
		return fmt.Errorf("unknown command %q", command)
	}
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
