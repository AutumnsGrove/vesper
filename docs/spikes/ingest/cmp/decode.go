package cmp

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// declared matches the label a page puts in its head: <meta charset=...>, <meta http-equiv=...
// content="text/html; charset=...">, or the XML declaration on an XHTML document.
var declared = regexp.MustCompile(`(?i)(?:charset|encoding)\s*=\s*["']?\s*([a-z0-9._:-]+)`)

// Decode turns a fetched body into UTF-8.
//
// The order is the page's own claim first, then the bytes: a declaration in the head or in an XML
// declaration wins, and a body that is already valid UTF-8 is left alone. x/net/html's own sniffing
// only reads the first 1024 bytes, so a page whose <meta charset> sits below a few long script tags
// is read as windows-1252 and arrives as mojibake without this.
func Decode(body []byte) []byte {
	if len(body) >= 3 && body[0] == 0xEF && body[1] == 0xBB && body[2] == 0xBF {
		return body[3:]
	}
	head := body
	if len(head) > 4096 {
		head = head[:4096]
	}
	if m := declared.FindSubmatch(head); m != nil {
		label := string(m[1])
		if l := strings.ToLower(label); l != "utf-8" && l != "utf8" {
			if enc, err := htmlindex.Get(label); err == nil {
				if out, _, err := transform.Bytes(enc.NewDecoder(), body); err == nil {
					return out
				}
			}
		}
	}
	if utf8.Valid(body) {
		return body
	}
	enc, _, _ := charset.DetermineEncoding(body, "")
	if enc == nil {
		return body
	}
	out, _, err := transform.Bytes(enc.NewDecoder(), body)
	if err != nil {
		return body
	}
	return out
}

// LooksUTF8 reports whether a body is valid UTF-8, so a mojibake page is visible in the report rather
// than being blamed on an extractor.
func LooksUTF8(body []byte) bool { return utf8.Valid(body) }
