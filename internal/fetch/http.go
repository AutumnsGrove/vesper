// Package fetch retrieves one pasted URL and refuses every address that is not public.
//
// It is the second package allowed to write to a socket (STANDARDS.md §1 names it beside internal/serve), and
// it is the only one that makes an outbound connection. Everything about it exists to make that one call safe
// and bounded: the scheme, the credentials, the address at dial time, the redirect count, the body cap and the
// deadline. Nothing here parses or decodes; internal/ingest owns what a page means.
package fetch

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

// The link bounds from the intake: 5 MiB of body, 10 s, 3 redirects, and no address that is not public.
const (
	MaxLinkBytes = 5 << 20
	linkTimeout  = 10 * time.Second
	maxRedirects = 3
)

var (
	// ErrBadScheme is a link that is not http or https. It exists separately from ErrBadLink because the
	// sentence a client needs is different: "only http and https" is actionable, "not one this box fetches"
	// is not.
	ErrBadScheme = errors.New("only http and https links are fetched")

	// ErrBadLink is a link with no host or with a credential in it. A credential in a URL ends up in a log
	// line, a referrer and a shell history, so it is refused rather than stripped.
	ErrBadLink = errors.New("that link is not one this box will fetch")

	// ErrBlockedAddress is a link whose address is loopback, private, link-local or on the tailnet. It is the
	// guard that makes a fetch from this box safe, and it is checked on the connection rather than the name.
	ErrBlockedAddress = errors.New("that address is not one this box fetches")

	// ErrTooManyRedirects is a link that bounces more than the intake allows. It is a 400: following it
	// further is not this box's problem.
	ErrTooManyRedirects = errors.New("that link redirects too many times")

	// ErrLinkTooLarge is a page over the 5 MiB bound, which is a 413 with the number in it.
	ErrLinkTooLarge = errors.New("that link is larger than the fetch bound")

	// ErrBadStatus is a site that answered with an error. The client pasted a dead link, so it is a 400 and the
	// sentence names the status the site gave.
	ErrBadStatus = errors.New("that link did not answer with a page")

	// ErrFetchTimeout is a site that took longer than the deadline, which is a 504.
	ErrFetchTimeout = errors.New("that link took too long to answer")

	// ErrUnreachable is a site that did not answer at all, which is a 502 and not the box's fault.
	ErrUnreachable = errors.New("that link did not answer")
)

// Link is a fetched page: the bytes as they arrived, and the content type the server declared, which is
// where the charset usually is.
type Link struct {
	Body        []byte
	ContentType string
}

// Fetcher is how a link is retrieved. The shipped implementation is HTTP; a test supplies its own, which is
// what lets the API read a link without a network.
type Fetcher interface {
	Fetch(ctx context.Context, raw string) (Link, error)
}

// HTTP is the shipped fetcher: the intake's bounds, and no proxy, because an environment proxy would be a
// second way out of the box that the address check knows nothing about.
//
// The address check lives on net.Dialer.Control and not on the parsed URL on purpose: a name can resolve to one
// address when the policy is checked and another when the connection is made. Control runs after resolution, on
// the address actually being connected to, so a DNS answer cannot change underneath it, and every redirect that
// dials is checked again.
type HTTP struct {
	client *http.Client

	// tests only
	allowLocal bool
	onDial     func(addr string)
	maxBytes   int64
	redirects  int
}

// New returns the shipped fetcher.
func New() *HTTP { return newHTTP(MaxLinkBytes, linkTimeout, maxRedirects) }

func newHTTP(maxBytes int64, timeout time.Duration, redirects int) *HTTP {
	f := &HTTP{maxBytes: maxBytes, redirects: redirects}
	dialer := &net.Dialer{
		Timeout: timeout,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %q", ErrBadLink, address)
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("%w: %q", ErrBadLink, host)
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
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > f.redirects {
				return fmt.Errorf("%w: more than %d", ErrTooManyRedirects, f.redirects)
			}
			return nil
		},
	}
	return f
}

// blockedList is spelled as prefixes so a reader can check each line against the range it claims.
var blockedList = []netip.Prefix{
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
	// A zone is a local interface name, as in ::1%lo or fe80::1%en0. Prefix.Contains answers false for every
	// zoned address, so a zone would slip past all of blockedList and reach loopback or a link-local peer.
	// Nothing she pastes has a zone in it, so it is refused rather than stripped.
	if addr.Zone() != "" {
		return true
	}
	for _, p := range blockedList {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// Fetch retrieves one link under every bound: scheme, credentials, address, redirects, size, deadline.
func (f *HTTP) Fetch(ctx context.Context, raw string) (Link, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Link{}, fmt.Errorf("%w: %w", ErrBadLink, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Link{}, fmt.Errorf("%w: %q", ErrBadScheme, u.Scheme)
	}
	if u.Host == "" || u.User != nil {
		return Link{}, fmt.Errorf("%w: %q", ErrBadLink, u.Redacted())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Link{}, fmt.Errorf("%w: %w", ErrBadLink, err)
	}
	req.Header.Set("User-Agent", "vesper/ingest")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := f.client.Do(req)
	if err != nil {
		return Link{}, classify(u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Link{}, fmt.Errorf("%w: %s answered %s", ErrBadStatus, u.Redacted(), strings.ToLower(resp.Status))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		return Link{}, classify(u, err)
	}
	if int64(len(body)) > f.maxBytes {
		return Link{}, fmt.Errorf("%w: more than %d bytes", ErrLinkTooLarge, f.maxBytes)
	}
	return Link{Body: body, ContentType: resp.Header.Get("Content-Type")}, nil
}

// classify turns a transport error into the one a client can act on: a deadline is a 504, an address that
// did not answer is a 502, and everything the guard refused already carries its own sentinel.
func classify(u *url.URL, err error) error {
	for _, known := range []error{ErrBadScheme, ErrBadLink, ErrBlockedAddress, ErrTooManyRedirects, ErrBadStatus, ErrLinkTooLarge} {
		if errors.Is(err, known) {
			return err
		}
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return fmt.Errorf("%w: %s", ErrFetchTimeout, u.Redacted())
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		// The caller's own deadline, not this box's: report it as it is so the API can answer 504 for a
		// budget and 499-shaped nothing for a client that left.
		return err
	}
	return fmt.Errorf("%w: %w", ErrUnreachable, err)
}
