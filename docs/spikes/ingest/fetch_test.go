package ingest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every address the box refuses, and the ones it must keep allowing. The tailnet range is the one that
// matters here: 100.64.0.0/10 is where both voice boxes live, and a pasted URL must not reach them.
func TestBlockedAddresses(t *testing.T) {
	cases := []struct {
		addr    string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.53", true},
		{"0.0.0.0", true},
		{"10.1.2.3", true},
		{"172.16.0.1", true},
		{"172.31.255.255", true},
		{"192.168.1.10", true},
		{"169.254.169.254", true}, // the cloud metadata endpoint
		{"100.64.0.1", true},
		{"100.101.102.103", true}, // a tailnet address
		{"100.127.255.254", true},
		{"255.255.255.255", true},
		{"224.0.0.1", true},
		{"::1", true},
		{"::", true},
		{"::ffff:127.0.0.1", true},  // v4-mapped loopback
		{"fd7a:115c:a1e0::1", true}, // unique local, which is what a tailnet name resolves to
		// A zone is a local interface name. Prefix.Contains answers false for every zoned address, so
		// without an explicit refusal these reach loopback and link-local peers.
		{"::1%lo", true},
		{"fe80::1%lo", true},
		{"fe80::1%en0", true},
		{"2001:db8::1%en0", true},
		{"fe80::1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"100.63.255.255", false}, // just below the CGNAT block
		{"100.128.0.1", false},    // just above it
		{"2606:4700:4700::1111", false},
	}
	for _, c := range cases {
		addr := mustAddr(t, c.addr)
		if got := blocked(addr); got != c.blocked {
			t.Errorf("blocked(%s) = %v, want %v", c.addr, got, c.blocked)
		}
	}
}

// A pasted URL that points at this machine is refused at dial time, so the refusal happens after the
// name resolved and cannot be talked out of it by a changing DNS answer.
func TestFetchRefusesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "should never be read")
	}))
	defer srv.Close()

	_, err := NewFetcher().Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}

	// The same server, reached through a zoned loopback literal. This is the shape that walked past the
	// first version of the check and returned a loopback server's body.
	_, port, splitErr := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if splitErr != nil {
		t.Fatal(splitErr)
	}
	zoned := "http://[::1%25lo]:" + port + "/"
	if _, err := NewFetcher().Fetch(context.Background(), zoned); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("%s: err = %v, want ErrBlockedAddress", zoned, err)
	}
}

// A cross-origin redirect has to dial, and every dial runs the control check. That is the mechanism by
// which a redirect cannot smuggle in a private address. (A same-origin redirect reuses the connection
// and therefore the address that was already checked, which is why this test uses two servers.)
func TestDialCheckedPerHop(t *testing.T) {
	var dials int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "arrived")
	}))
	defer target.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer first.Close()

	f := newFetcher(MaxURLBytes, FetchTimeout, MaxRedirects)
	f.allowLocal = true
	f.onDial = func(string) { dials++ }

	if _, err := f.Fetch(context.Background(), first.URL); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if dials != 2 {
		t.Fatalf("%d dials for a cross-origin redirect, want 2", dials)
	}
}

func TestRedirectCap(t *testing.T) {
	three := redirectServer(t, 3)
	defer three.Close()
	f := newFetcher(MaxURLBytes, FetchTimeout, MaxRedirects)
	f.allowLocal = true
	if _, err := f.Fetch(context.Background(), three.URL+"/0"); err != nil {
		t.Fatalf("three redirects should be allowed: %v", err)
	}

	four := redirectServer(t, 4)
	defer four.Close()
	if _, err := f.Fetch(context.Background(), four.URL+"/0"); !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("err = %v, want ErrTooManyRedirects", err)
	}
}

func redirectServer(t *testing.T, hops int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		if n < hops {
			http.Redirect(w, r, "/"+strconv.Itoa(n+1), http.StatusFound)
			return
		}
		fmt.Fprint(w, "arrived")
	}))
}

func TestBodyCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write(bytesRepeat('c', 4<<10))
	}))
	defer srv.Close()

	f := newFetcher(1<<10, FetchTimeout, MaxRedirects)
	f.allowLocal = true
	if _, err := f.Fetch(context.Background(), srv.URL); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("err = %v, want ErrBodyTooLarge", err)
	}
}

func TestDeadline(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()
	defer close(release)

	f := newFetcher(MaxURLBytes, 50*time.Millisecond, MaxRedirects)
	f.allowLocal = true
	start := time.Now()
	if _, err := f.Fetch(context.Background(), srv.URL); err == nil {
		t.Fatal("a slow server should hit the deadline")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("took %v, the deadline did not fire", elapsed)
	}
}

func TestRefusedRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	f := newFetcher(MaxURLBytes, FetchTimeout, MaxRedirects)
	f.allowLocal = true

	for _, c := range []struct {
		url  string
		want error
	}{
		{"file:///etc/passwd", ErrBadScheme},
		{"ftp://example.com/x", ErrBadScheme},
		{"https://user:pass@example.com/x", ErrBadURL},
		{"not a url at all", ErrBadScheme},
		{srv.URL + "/missing", nil},
	} {
		_, err := f.Fetch(context.Background(), c.url)
		switch {
		case c.want == nil:
			if err == nil || !strings.Contains(err.Error(), "404") {
				t.Errorf("%s: err = %v, want a 404 error", c.url, err)
			}
		case !errors.Is(err, c.want):
			t.Errorf("%s: err = %v, want %v", c.url, err, c.want)
		}
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	addr, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return addr
}
