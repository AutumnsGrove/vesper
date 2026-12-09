package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"testing"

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
