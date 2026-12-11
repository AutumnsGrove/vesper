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
// matters here: 100.64.0.0/10 is where the voice box lives, and a pasted link must not reach it.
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
		addr, err := netip.ParseAddr(c.addr)
		if err != nil {
			t.Fatalf("parse %q: %v", c.addr, err)
		}
		if got := blocked(addr); got != c.blocked {
			t.Errorf("blocked(%s) = %v, want %v", c.addr, got, c.blocked)
		}
	}
}

// A pasted link that points at this machine is refused at dial time, so the refusal happens after the name
// resolved and cannot be talked out of it by a changing DNS answer.
func TestFetchRefusesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "should never be read")
	}))
	defer srv.Close()

	if _, err := NewFetcher().Fetch(context.Background(), srv.URL); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}

	// The same server, reached through a zoned loopback literal. This is the shape that walked past the first
	// version of the check and returned a loopback server's body.
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	zoned := "http://[::1%25lo]:" + port + "/"
	if _, err := NewFetcher().Fetch(context.Background(), zoned); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("%s: err = %v, want ErrBlockedAddress", zoned, err)
	}
}

// A cross-origin redirect has to dial, and every dial runs the control check. That is the mechanism by which a
// redirect cannot smuggle in a private address. A same-origin redirect reuses the connection and therefore the
// address that was already checked, which is why this test uses two servers.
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

	f := localFetcher(MaxLinkBytes, linkTimeout)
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
	f := localFetcher(MaxLinkBytes, linkTimeout)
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
		fmt.Fprint(w, strings.Repeat("c", 4<<10))
	}))
	defer srv.Close()

	f := localFetcher(1<<10, linkTimeout)
	if _, err := f.Fetch(context.Background(), srv.URL); !errors.Is(err, ErrLinkTooLarge) {
		t.Fatalf("err = %v, want ErrLinkTooLarge", err)
	}
}

// A slow server is a 504 rather than an answer owed to a page that never arrives.
func TestDeadline(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()
	defer close(release)

	f := localFetcher(MaxLinkBytes, 50*time.Millisecond)
	start := time.Now()
	_, err := f.Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrFetchTimeout) {
		t.Fatalf("err = %v, want ErrFetchTimeout", err)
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

	f := localFetcher(MaxLinkBytes, linkTimeout)
	for _, c := range []struct {
		link string
		want error
	}{
		{"file:///etc/passwd", ErrBadScheme},
		{"ftp://example.com/x", ErrBadScheme},
		{"https://user:pass@example.com/x", ErrBadLink},
		{"not a url at all", ErrBadScheme},
		{srv.URL + "/missing", ErrBadStatus},
	} {
		if _, err := f.Fetch(context.Background(), c.link); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.link, err, c.want)
		}
	}
}

// The content type is half of what a fetched page says about itself, because the charset is usually there and
// not in the bytes.
func TestFetchKeepsTheContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		fmt.Fprint(w, "<html><body><p>words</p></body></html>")
	}))
	defer srv.Close()

	link, err := localFetcher(MaxLinkBytes, linkTimeout).Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if link.ContentType != "text/html; charset=iso-8859-1" {
		t.Errorf("content type = %q", link.ContentType)
	}
}

// localFetcher is the shipped fetcher with its one safety rule off, which is the only way a test can point it
// at its own server. Nothing in the product builds one of these.
func localFetcher(maxBytes int64, timeout time.Duration) *Fetcher {
	f := newFetcher(maxBytes, timeout, maxRedirects)
	f.allowLocal = true
	return f
}
