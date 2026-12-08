package main

import (
	"bytes"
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
