package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// The URL bounds the intake sets: 5 MiB body, 10 s, 3 redirects, and refusal of anything that is not a
// public address at dial time.
const (
	MaxURLBytes  = 5 << 20
	MaxRedirects = 3
	FetchTimeout = 10 * time.Second
)

var (
	ErrBadScheme        = errors.New("only http and https are fetched")
	ErrBadURL           = errors.New("url is not one this box will fetch")
	ErrBlockedAddress   = errors.New("address is not public")
	ErrTooManyRedirects = errors.New("too many redirects")
	ErrBodyTooLarge     = errors.New("response body is larger than the cap")
)

// Fetcher is a one-URL-at-a-time HTTP client whose dialer refuses non-public addresses.
//
// The check is on the dialer and not on the parsed URL on purpose: a name can resolve to one address
// when the policy is checked and another when the connection is made. net.Dialer.Control runs after
// resolution, on the address actually being connected to, so a DNS answer cannot change underneath it.
// CheckRedirect does nothing but count, because every hop dials again and every dial is checked.
type Fetcher struct {
	client *http.Client

	// tests only
	allowLocal bool
	onDial     func(addr string)
	maxBytes   int64
	timeout    time.Duration
	redirects  int
}

// NewFetcher is the shipped configuration.
func NewFetcher() *Fetcher {
	return newFetcher(MaxURLBytes, FetchTimeout, MaxRedirects)
}

func newFetcher(maxBytes int64, timeout time.Duration, redirects int) *Fetcher {
	f := &Fetcher{maxBytes: maxBytes, timeout: timeout, redirects: redirects}
	dialer := &net.Dialer{
		Timeout: timeout,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %q", ErrBadURL, address)
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("%w: %q", ErrBadURL, host)
			}
			if f.onDial != nil {
				f.onDial(address)
			}
			if !f.allowLocal && blocked(addr) {
				return fmt.Errorf("%w: %s", ErrBlockedAddress, addr)
			}
			return nil
		},
	}
	f.client = &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: nil},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > f.redirects {
				return fmt.Errorf("%w: more than %d", ErrTooManyRedirects, f.redirects)
			}
			return nil
		},
	}
	return f
}

// blockList is spelled as prefixes so a reader can check each line against the range it claims.
var blockList = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // this host
	netip.MustParsePrefix("10.0.0.0/8"),     // RFC 1918
	netip.MustParsePrefix("100.64.0.0/10"),  // carrier NAT, which is also the tailnet
	netip.MustParsePrefix("127.0.0.0/8"),    // loopback
	netip.MustParsePrefix("169.254.0.0/16"), // link-local, including the metadata endpoints
	netip.MustParsePrefix("172.16.0.0/12"),  // RFC 1918
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("192.168.0.0/16"), // RFC 1918
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("224.0.0.0/4"),    // multicast
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved, and 255.255.255.255 is in it
	netip.MustParsePrefix("::/128"),         // unspecified
	netip.MustParsePrefix("::1/128"),        // loopback
	netip.MustParsePrefix("fc00::/7"),       // unique local
	netip.MustParsePrefix("fe80::/10"),      // link-local
	netip.MustParsePrefix("ff00::/8"),       // multicast
}

// blocked answers whether an address is one this box will not connect to.
func blocked(addr netip.Addr) bool {
	addr = addr.Unmap() // ::ffff:127.0.0.1 is 127.0.0.1
	if !addr.IsValid() {
		return true
	}
	// A zone is a local interface name, as in ::1%lo or fe80::1%en0. Prefix.Contains answers false for
	// every zoned address, so a zone would slip past all of blockList and reach loopback or a link-local
	// peer. Nothing she pastes has a zone in it, so it is refused rather than stripped.
	if addr.Zone() != "" {
		return true
	}
	for _, p := range blockList {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// Fetch retrieves one URL under every bound: scheme, credentials, address, redirects, size, deadline.
func (f *Fetcher) Fetch(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: %q", ErrBadScheme, u.Scheme)
	}
	if u.Host == "" || u.User != nil {
		// A credential in a URL ends up in a log line, a referrer and a shell history. Refuse it.
		return nil, fmt.Errorf("%w: %q", ErrBadURL, raw)
	}

	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadURL, err)
	}
	req.Header.Set("User-Agent", "vesper/ingest")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("fetch %s: %s", u.Redacted(), strings.ToLower(resp.Status))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", u.Redacted(), err)
	}
	if int64(len(body)) > f.maxBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrBodyTooLarge, f.maxBytes)
	}
	return body, nil
}
