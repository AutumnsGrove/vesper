package cmp

import (
	"net/url"

	readeck "codeberg.org/readeck/go-readability/v2"
	fowler "github.com/ryanfowler/readability"
	"golang.org/x/net/html"
)

// Fowler is github.com/ryanfowler/readability, an idiomatic port of Mozilla Readability that depends
// on golang.org/x/net/html and nothing else.
func Fowler(doc *html.Node, pageURL string) (Result, error) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return Result{}, err
	}
	a, err := fowler.ParseNode(doc, u.String())
	if err != nil {
		return Result{Name: "fowler", Err: err}, nil
	}
	if a.Node == nil {
		return Result{Name: "fowler", Err: errEmpty}, nil
	}
	return Result{Name: "fowler", Node: a.Node, Text: String(a.Node)}, nil
}

// Readeck is codeberg.org/readeck/go-readability/v2, the maintained fork of go-shiori/go-readability
// used by the Readeck read-it-later app.
func Readeck(doc *html.Node, pageURL string) (Result, error) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return Result{}, err
	}
	a, err := readeck.FromDocument(doc, u)
	if err != nil {
		return Result{Name: "readeck", Err: err}, nil
	}
	if a.Node == nil {
		return Result{Name: "readeck", Err: errEmpty}, nil
	}
	return Result{Name: "readeck", Node: a.Node, Text: String(a.Node)}, nil
}

// Hand is the hand-written pass.
func Hand(doc *html.Node) (Result, error) {
	n := Handwritten(doc)
	if n == nil {
		return Result{Name: "hand", Err: errEmpty}, nil
	}
	return Result{Name: "hand", Node: n, Text: String(n)}, nil
}

type emptyErr struct{}

func (emptyErr) Error() string { return "extractor returned no content" }

var errEmpty = emptyErr{}
