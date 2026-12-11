package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/fetch"
)

// unguarded is a fetcher with no address guard, which is the only way a test can read its own server: the
// shipped one refuses loopback on purpose. It is a fake for the one call a test needs, not a loosened fetcher.
type unguarded struct{}

func (unguarded) Fetch(ctx context.Context, raw string) (fetch.Link, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return fetch.Link{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fetch.Link{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fetch.Link{}, err
	}
	return fetch.Link{Body: body, ContentType: resp.Header.Get("Content-Type")}, nil
}

// A link becomes one document with one chapter: the prose, and none of the furniture around it.
func TestReadURLIsOneChapter(t *testing.T) {
	const page = `<!doctype html><html><head><meta property="og:title" content="The Piece"></head><body>
		<nav><a href="/">Home</a><a href="/about">About</a></nav>
		<article>
			<h1>A heading the social card overrides</h1>
			<p>The first paragraph of the piece, long enough to be scored as prose by any measure.</p>
			<p>The second paragraph, which is also here so the container has more than one of them.</p>
		</article>
		<footer><p>Copyright 2026. All rights reserved.</p></footer>
	</body></html>`
	srv := pageServer(t, "text/html; charset=utf-8", page)
	doc, err := ReadURL(t.Context(), srv.URL, unguarded{})
	if err != nil {
		t.Fatalf("ReadURL: %v", err)
	}
	if doc.Source != "url" || doc.Title != "The Piece" {
		t.Errorf("doc = %q / %q", doc.Source, doc.Title)
	}
	if doc.Stats.TitleSource != "og:title" {
		t.Errorf("title source = %q", doc.Stats.TitleSource)
	}
	if len(doc.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1", len(doc.Chapters))
	}
	text := doc.Chapters[0].Text
	for _, want := range []string{"The first paragraph of the piece", "The second paragraph, which is also"} {
		if !strings.Contains(text, want) {
			t.Errorf("chapter is missing %q:\n%s", want, text)
		}
	}
	for _, drop := range []string{"Home", "About", "Copyright"} {
		if strings.Contains(text, drop) {
			t.Errorf("chapter kept chrome %q:\n%s", drop, text)
		}
	}
	if paragraphs := strings.Split(text, "\n\n"); len(paragraphs) != 3 {
		t.Errorf("got %d paragraphs, want 3 (a heading and two paragraphs):\n%s", len(paragraphs), text)
	}
}

// pageServer answers every request with the same body and content type.
func pageServer(t *testing.T, contentType, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The title the page gives itself, in the order that is usually right, and the address as the last resort.
func TestReadURLTitleOrder(t *testing.T) {
	cases := []struct {
		name string
		page string
		want string
		from string
	}{
		{
			name: "the social card wins",
			page: `<html><head><meta property="og:title" content="Card Title"><title>Site Name</title></head>
				<body><h1>The Heading</h1><p>A paragraph long enough that the page has prose to read at all.</p></body></html>`,
			want: "Card Title", from: "og:title",
		},
		{
			name: "then the page's own heading",
			page: `<html><head><title>Site | A long site name</title></head>
				<body><h1>The Heading</h1><p>A paragraph long enough that the page has prose to read at all.</p></body></html>`,
			want: "The Heading", from: "heading",
		},
		{
			name: "then the title element",
			page: `<html><head><title>A title element</title></head>
				<body><p>A paragraph long enough that the page has prose to read at all.</p></body></html>`,
			want: "A title element", from: "title",
		},
		{
			name: "and the address when the page says nothing",
			page: `<html><body><p>A paragraph long enough that the page has prose to read at all.</p></body></html>`,
			want: "127.0.0.1", from: "host", // the address she pasted, port and all
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := pageServer(t, "text/html; charset=utf-8", c.page)
			doc, err := ReadURL(t.Context(), srv.URL, unguarded{})
			if err != nil {
				t.Fatalf("ReadURL: %v", err)
			}
			if !strings.HasPrefix(doc.Title, c.want) || doc.Stats.TitleSource != c.from {
				t.Errorf("title = %q from %q, want %q from %q", doc.Title, doc.Stats.TitleSource, c.want, c.from)
			}
		})
	}
}

// A page that says it is not UTF-8 is decoded by what it said, before anything else has an opinion. This is
// the case x/net/html's own sniffer gets wrong: it reads only the first 1,024 bytes, and a page whose <meta>
// sits below its scripts arrives as mojibake.
func TestReadURLDecodesThePageItWasGiven(t *testing.T) {
	// こんにちは in Shift_JIS, declared in a meta tag more than a kilobyte into the document.
	shiftJIS := "\x82\xb1\x82\xf1\x82\xc9\x82\xbf\x82\xcd"
	page := `<html><head>` + strings.Repeat(`<script>var padding = 1;</script>`, 80) +
		`<meta http-equiv="Content-Type" content="text/html; charset=shift_jis"></head>` +
		`<body><p>` + shiftJIS + `</p></body></html>`
	srv := pageServer(t, "text/html", page)
	doc, err := ReadURL(t.Context(), srv.URL, unguarded{})
	if err != nil {
		t.Fatalf("ReadURL: %v", err)
	}
	if !strings.Contains(doc.Chapters[0].Text, "こんにちは") {
		t.Errorf("text = %q, want the Shift_JIS page decoded", doc.Chapters[0].Text)
	}

	// The header's charset is the page's own claim too, and it comes first.
	latin := "<html><head><title>Latin page</title></head><body><p>caf\xe9 and na\xefve</p></body></html>"
	srv = pageServer(t, "text/html; charset=iso-8859-1", latin)
	doc, err = ReadURL(t.Context(), srv.URL, unguarded{})
	if err != nil {
		t.Fatalf("ReadURL: %v", err)
	}
	if !strings.Contains(doc.Chapters[0].Text, "café and naïve") {
		t.Errorf("text = %q, want the ISO-8859-1 page decoded", doc.Chapters[0].Text)
	}
}

// A link to this machine is refused before anything is fetched, and it says so as the client's mistake.
func TestReadURLRefusesABlockedAddress(t *testing.T) {
	srv := pageServer(t, "text/html; charset=utf-8", `<html><body><p>words</p></body></html>`)
	if _, err := ReadURL(t.Context(), srv.URL, fetch.New()); !errors.Is(err, fetch.ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}
}

// A page with no prose in it is not a document, and the refusal says what to do instead.
func TestReadURLRefusesAPageWithNoProse(t *testing.T) {
	srv := pageServer(t, "text/html; charset=utf-8", `<html><body><div><img src="a.png"></div></body></html>`)
	_, err := ReadURL(t.Context(), srv.URL, unguarded{})
	if !errors.Is(err, ErrNotBook) {
		t.Fatalf("err = %v, want ErrNotBook", err)
	}
}
