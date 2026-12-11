// Command extractcmp answers Q2 of the ingest feasibility note: which extractor should
// internal/ingest use for a pasted link. It fetches ten real pages through the spike's own Fetcher,
// runs three extractors on each page, checks each answer against gold snippets, and prints one
// markdown table plus a dump of every output.
//
// It is a measurement, not a fixture. It needs the network, and its output is recorded in
// ../../../2026-12-11-ingest-feasibility.md rather than asserted.
//
//	go run ./cmd/extractcmp
//	go run ./cmd/extractcmp -only guardian -out /tmp/extractcmp
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	ingest "github.com/AutumnsGrove/vesper/docs/spikes/ingest"
	"github.com/AutumnsGrove/vesper/docs/spikes/ingest/cmp"
	"golang.org/x/net/html"
)

type article struct {
	slug string
	url  string
	note string
	// keep is three passages from the page's own content, start to end. An extractor that misses one
	// has dropped part of the thing she asked to read.
	keep []string
	// junk is strings from the page's chrome: navigation, consent, newsletter, related links. An
	// extractor that keeps one is narrating furniture.
	junk []string
}

// Ten pages, chosen for different shapes rather than different sites: a reference page with citations,
// docs with a sidebar, a post with code, a table layout from 1998, a minimal blog, a news article
// behind a consent wall, a recipe inside a React app, a newsletter, a Shift_JIS novel, and a page that
// is not an article at all. The snippets were read off the source dumps, not off an extractor's answer.
var articles = []article{
	{
		slug: "wikipedia", url: "https://en.wikipedia.org/wiki/Readability", note: "reference, citations, nav rail",
		keep: []string{"Reading difficulty\" redirects here", "Higher readability in a text eases reading effort", "Laurs, Thomas. 2025"},
		junk: []string{"Jump to content", "Toggle the table of contents", "Personal tools"},
	},
	{
		slug: "mdn", url: "https://developer.mozilla.org/en-US/docs/Web/HTML/Element/article", note: "docs with sidebar",
		keep: []string{"This feature is well established and works across many devices", "A given document can have multiple articles in it", "Any element that accepts flow content"},
		junk: []string{"Skip to main content", "Community Participation Guidelines", "Telemetry Settings"},
	},
	{
		slug: "goblog", url: "https://go.dev/blog/routing-enhancements", note: "technical post with code",
		keep: []string{"Go 1.22 brings two enhancements to the net/http package’s router", "net/http.Request has a SetPathValue method", "see the net/http.ServeMux documentation"},
		junk: []string{"Skip to Main Content", "go.dev uses cookies", "Report an Issue"},
	},
	{
		slug: "pg", url: "https://paulgraham.com/greatwork.html", note: "table layout, no semantic markup",
		keep: []string{"If you collected lists of techniques for doing great work", "Working on an unfashionable problem can be very pleasing", "Thanks to Trevor Blackwell"},
	},
	{
		slug: "danluu", url: "https://danluu.com/cocktail-ideas/", note: "minimal personal blog",
		keep: []string{"You don't have to be at a party to see this phenomenon", "I still fall prey to this all the time", "thousands of hours of applied effort are required"},
		junk: []string{"Bluesky Twitter RSS", "A decade of major cache incidents at Twitter"},
	},
	{
		slug: "guardian", url: "https://www.theguardian.com/music/2026/dec/11/don-mclean-death-american-pie-a-song-so-big-it-will-never-die", note: "news, consent banner",
		keep: []string{"Inside the Tin and Lint", "Most places wouldn’t bother insisting that a song was written there", "this’ll be the day that I die"},
		junk: []string{"Skip to main content", "Print subscriptions", "© 2026 Guardian News & Media"},
	},
	{
		slug: "kingarthur", url: "https://www.kingarthurbaking.com/recipes/classic-sandwich-bread-recipe", note: "recipe in a JS app",
		keep: []string{"Made with all of the ingredients that make homemade white bread superior", "Gently deflate the dough", "your finished bread should stay soft and fresh for up to a week"},
		junk: []string{"10% off $50", "Baking School Login", "Main Menu"},
	},
	{
		slug: "substack", url: "https://jacksketti.substack.com/p/long-roads-long-reads", note: "newsletter chrome",
		keep: []string{"When I’m driving with the fam", "Focus showed me a way into a story", "Youth truly is wasted on the young"},
		junk: []string{"Start your Substack", "© 2026 Jaq Morrill", "Discussion about this post"},
	},
	{
		slug: "aozora", url: "https://www.aozora.gr.jp/cards/000148/files/773_14560.html", note: "Shift_JIS XHTML novel",
		keep: []string{"私（わたくし）はその人を常に先生と呼んでいた", "その中に動かずにいる父の病気は", "私は私の過去を善悪ともに他（ひと）の参考に供するつもりです"},
		junk: []string{"図書カード", "JIS X 0213"},
	},
	{
		slug: "hn", url: "https://news.ycombinator.com/item?id=8863", note: "a thread, not an article",
		keep: []string{"My YC app: Dropbox - Throw away your USB drive", "Then u would win this YC for sure", "How are conflicts handled?"},
		junk: []string{"Hacker Newsnew", "Guidelines | FAQ", "Search:"},
	},
}

type answer struct {
	res   cmp.Result
	stat  cmp.Stats
	keep  int
	junk  int
	total int
}

type row struct {
	a       article
	bytes   int
	source  cmp.Page
	decoded bool
	answers []answer
	err     error
}

func main() {
	out := flag.String("out", "/tmp/extractcmp", "directory for the text dumps")
	only := flag.String("only", "", "comma-separated slugs")
	flag.Parse()

	want := map[string]bool{}
	for _, s := range strings.Split(*only, ",") {
		if s != "" {
			want[s] = true
		}
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}
	fetcher := ingest.NewFetcher()
	var rows []row
	for _, a := range articles {
		if len(want) > 0 && !want[a.slug] {
			continue
		}
		r := one(fetcher, a, *out)
		rows = append(rows, r)
		if r.err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", a.slug, r.err)
			continue
		}
		fmt.Fprintf(os.Stderr, "%s: %d bytes, %d source chars\n", a.slug, r.bytes, r.source.SourceTxt)
	}
	report(rows)
}

func one(f *ingest.Fetcher, a article, out string) row {
	r := row{a: a}
	body, err := f.Fetch(context.Background(), a.url)
	if err != nil {
		r.err = err
		return r
	}
	r.bytes = len(body)
	if !cmp.LooksUTF8(body) {
		r.decoded = true
	}
	doc, err := html.Parse(bytes.NewReader(cmp.Decode(body)))
	if err != nil {
		r.err = fmt.Errorf("parse: %w", err)
		return r
	}
	r.source = cmp.Source(doc)

	dump := func(name, text string) {
		_ = os.WriteFile(filepath.Join(out, a.slug+"-"+name+".txt"), []byte(text), 0o644)
	}
	dump("source", cmp.String(doc))

	for _, fn := range []struct {
		name string
		run  func(*html.Node) (cmp.Result, error)
	}{
		{"hand", cmp.Hand},
		{"fowler", func(n *html.Node) (cmp.Result, error) { return cmp.Fowler(n, a.url) }},
		{"readeck", func(n *html.Node) (cmp.Result, error) { return cmp.Readeck(n, a.url) }},
	} {
		start := time.Now()
		res, err := fn.run(doc)
		if err != nil {
			res = cmp.Result{Name: fn.name, Err: err}
		}
		res.MS = float64(time.Since(start).Microseconds()) / 1000
		var ans answer
		ans.res = res
		if res.Err == nil {
			dump(fn.name, res.Text)
			ans.stat = cmp.Summarize(res)
			// Snippets are matched against the text with paragraph breaks flattened, because an
			// extractor that splits a paragraph in two places has kept the words, and the product
			// re-flattens every block through text.Normalise anyway.
			flat := strings.Join(strings.Fields(res.Text), " ")
			ans.total = len(a.keep) + len(a.junk)
			for _, s := range a.keep {
				if strings.Contains(flat, s) {
					ans.keep++
				} else {
					fmt.Fprintf(os.Stderr, "  %s/%s missed: %q\n", a.slug, ans.res.Name, s)
				}
			}
			for _, s := range a.junk {
				if strings.Contains(flat, s) {
					ans.junk++
					fmt.Fprintf(os.Stderr, "  %s/%s kept junk: %q\n", a.slug, ans.res.Name, s)
				}
			}
		}
		r.answers = append(r.answers, ans)
	}
	return r
}

func report(rows []row) {
	fmt.Println("| page | bytes | source chars | extractor | chars | blocks | link density | kept | junk | ms |")
	fmt.Println("|---|---:|---:|---|---:|---:|---:|---:|---:|---:|")

	type tot struct{ keep, junk, missed int }
	sum := map[string]*tot{}

	for _, r := range rows {
		if r.err != nil {
			fmt.Printf("| %s | | | all | fetch: %v | | | | | |\n", r.a.slug, r.err)
			continue
		}
		for _, ans := range r.answers {
			if sum[ans.res.Name] == nil {
				sum[ans.res.Name] = &tot{}
			}
			if ans.res.Err != nil {
				fmt.Printf("| %s | %d | %d | %s | error: %v | | | | | %.1f |\n",
					r.a.slug, r.bytes, r.source.SourceTxt, ans.res.Name, ans.res.Err, ans.res.MS)
				sum[ans.res.Name].missed += len(r.a.keep)
				continue
			}
			fmt.Printf("| %s | %d | %d | %s | %d | %d | %.3f | %d/%d | %d/%d | %.1f |\n",
				r.a.slug, r.bytes, r.source.SourceTxt, ans.res.Name,
				ans.stat.Chars, ans.stat.Blocks, ans.stat.LinkDens,
				ans.keep, len(r.a.keep), ans.junk, len(r.a.junk), ans.res.MS)
			sum[ans.res.Name].keep += ans.keep
			sum[ans.res.Name].junk += ans.junk
			sum[ans.res.Name].missed += len(r.a.keep) - ans.keep
		}
	}

	fmt.Println()
	fmt.Println("| extractor | passages kept | passages missed | chrome kept | ms, ten pages |")
	fmt.Println("|---|---:|---:|---:|---:|")
	ms := map[string]float64{}
	for _, r := range rows {
		if r.err != nil {
			continue
		}
		for _, ans := range r.answers {
			ms[ans.res.Name] += ans.res.MS
		}
	}
	for _, n := range []string{"hand", "fowler", "readeck"} {
		v := sum[n]
		if v == nil {
			continue
		}
		fmt.Printf("| %s | %d | %d | %d | %.1f |\n", n, v.keep, v.missed, v.junk, ms[n])
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
