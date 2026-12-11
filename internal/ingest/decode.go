package ingest

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// decodeBody turns a fetched page into UTF-8.
//
// The order is the standard's and the page's own claim before the bytes: a byte order mark, then the transport
// charset, then a declaration in the document, then trust a body that is already valid UTF-8, and only then
// the library's prescan. Each of those is a decision that stops the ones below it, because a page that
// declares an encoding and is then decoded by something else arrives as mojibake, which looks exactly like an
// extractor that failed.
//
// The library's own sniffing is last on purpose. It reads only the first 1,024 bytes, so a page whose
// <meta charset> sits below a few long <script> tags is read as windows-1252 by it, and a real recipe page did
// exactly that. It also does not read an XHTML <?xml ... encoding="Shift_JIS"?> at all, which a Japanese novel
// did.
func decodeBody(body []byte, contentType string) []byte {
	if len(body) >= 3 && body[0] == 0xEF && body[1] == 0xBB && body[2] == 0xBF {
		return body[3:]
	}
	if enc := bomEncoding(body); enc != nil {
		return decodeWith(enc, body)
	}
	if enc, ok := labelEncoding(charsetFromContentType(contentType)); ok {
		return decodeWith(enc, body) // nil encoding is UTF-8, and the bytes are already the answer
	}
	head := body
	if len(head) > 4096 {
		head = head[:4096]
	}
	if enc, ok := labelEncoding(declaredPageCharset(head)); ok {
		return decodeWith(enc, body)
	}
	if utf8.Valid(body) {
		return body
	}
	enc, _, _ := charset.DetermineEncoding(body, contentType)
	return decodeWith(enc, body)
}

// decodeWith decodes the body, and falls back to the bytes as they arrived when the decoder refuses them:
// half a page of text is better than a link that answers nothing. A nil encoding is UTF-8, which needs nothing.
func decodeWith(enc encoding.Encoding, body []byte) []byte {
	if enc == nil {
		return body
	}
	out, _, err := transform.Bytes(enc.NewDecoder(), body)
	if err != nil {
		return body
	}
	return out
}

// labelEncoding turns a WHATWG label ("utf-8", "ISO-8859-1", "shift_jis") into its encoding. The second return
// says whether the label was one this box knows: UTF-8 is recognised and has no encoding to apply, which is not
// the same answer as "there was no label". Collapsing the two is how a correct utf-8 header came to be
// overridden by a stale <meta> on the same page.
func labelEncoding(label string) (encoding.Encoding, bool) {
	label = strings.TrimSpace(strings.ToLower(label))
	if label == "" {
		return nil, false
	}
	switch label {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return nil, true
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		return nil, false
	}
	return enc, true
}

// bomEncoding is the one declaration a page cannot get wrong, because the bytes name themselves.
func bomEncoding(body []byte) encoding.Encoding {
	switch {
	case len(body) >= 2 && body[0] == 0xFF && body[1] == 0xFE:
		enc, _ := htmlindex.Get("utf-16le")
		return enc
	case len(body) >= 2 && body[0] == 0xFE && body[1] == 0xFF:
		enc, _ := htmlindex.Get("utf-16be")
		return enc
	}
	return nil
}

// charsetFromContentType pulls the charset out of a header like `text/html; charset="iso-8859-1"`.
func charsetFromContentType(contentType string) string {
	lower := asciiLower(contentType)
	i := strings.Index(lower, "charset=")
	if i < 0 {
		return ""
	}
	return trimLabel(contentType[i+len("charset="):])
}

// declaredPageCharset reads the charset a document claims for itself: the XML declaration on an XHTML file, or
// a <meta> in the head.
//
// It is a small scanner and not a text search, because a text search finds `<meta` inside an inline script or a
// comment and takes it for the page's declaration. On a page that is otherwise fine, that false positive is the
// difference between prose and `cafÃ©`.
func declaredPageCharset(head []byte) string {
	s := string(head)
	lower := asciiLower(s)

	// An XML declaration is the first thing in the file, or it is not a declaration.
	if i := strings.Index(lower, "<?xml"); i >= 0 && i < 16 {
		if j := strings.Index(s[i:], "?>"); j > 0 {
			if v := attrValue(s[i:i+j], "encoding"); v != "" {
				return v
			}
		}
	}

	for i := 0; i < len(s); {
		if s[i] != '<' {
			i++
			continue
		}
		rest := lower[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			end := strings.Index(lower[i+4:], "-->")
			if end < 0 {
				return ""
			}
			i += 4 + end + 3
		case strings.HasPrefix(rest, "<body"), strings.HasPrefix(rest, "</head"):
			// The declaration has to be in the head; a <meta> after the body has started is not one.
			return ""
		case strings.HasPrefix(rest, "<meta") && afterTagName(lower, i+len("<meta")):
			end := tagEnd(s, i)
			if end < 0 {
				return ""
			}
			tag := s[i:end]
			if v := attrValue(tag, "charset"); v != "" {
				return v
			}
			if v := attrValue(tag, "content"); v != "" {
				if k := strings.Index(asciiLower(v), "charset="); k >= 0 {
					// An empty label is a malformed meta, not a declaration: keep looking rather than stop.
					if label := trimLabel(v[k+len("charset="):]); label != "" {
						return label
					}
				}
			}
			i = end
		case rawTextAt(lower, i):
			// A script, style, textarea or title holds text, not markup: `<meta` inside one is a string.
			name := tagName(lower, i)
			end := strings.Index(lower[i:], "</"+name)
			if end < 0 {
				return ""
			}
			i += end + len("</"+name)
		default:
			end := tagEnd(s, i)
			if end < 0 {
				return ""
			}
			i = end
		}
	}
	return ""
}

// rawTextAt answers whether the tag starting at i opens an element whose content is text rather than markup.
func rawTextAt(lower string, i int) bool {
	for _, name := range []string{"script", "style", "textarea", "title"} {
		if strings.HasPrefix(lower[i:], "<"+name) && afterTagName(lower, i+1+len(name)) {
			return true
		}
	}
	return false
}

// tagName is the element name of the tag starting at i, lowercased.
func tagName(lower string, i int) string {
	j := i + 1
	for j < len(lower) && (lower[j] >= 'a' && lower[j] <= 'z' || lower[j] >= '0' && lower[j] <= '9') {
		j++
	}
	return lower[i+1 : j]
}

// afterTagName reports whether i ends an element name rather than continuing it, so `<meta` is not `<metadata`.
func afterTagName(lower string, i int) bool {
	if i >= len(lower) {
		return true
	}
	switch lower[i] {
	case ' ', '\t', '\r', '\n', '>', '/':
		return true
	}
	return false
}

// tagEnd is the index just past the `>` that closes the tag starting at i, skipping quoted attribute values so
// a `>` inside one does not end the tag early. It returns -1 when the tag is never closed.
func tagEnd(s string, i int) int {
	var quote byte
	for j := i + 1; j < len(s); j++ {
		switch {
		case quote != 0:
			if s[j] == quote {
				quote = 0
			}
		case s[j] == '"' || s[j] == '\'':
			quote = s[j]
		case s[j] == '>':
			return j + 1
		}
	}
	return -1
}

// attrValue finds `name=value` in a tag, with or without quotes, and returns the value unquoted.
func attrValue(tag, name string) string {
	lower := asciiLower(tag)
	for from := 0; ; {
		i := strings.Index(lower[from:], name)
		if i < 0 {
			return ""
		}
		i += from
		after := i + len(name)
		// The name has to be the whole attribute name, so `data-charset` is not `charset`.
		if i > 0 && isNameByte(lower[i-1]) {
			from = after
			continue
		}
		for after < len(tag) && (tag[after] == ' ' || tag[after] == '\t' || tag[after] == '\n' || tag[after] == '\r') {
			after++
		}
		if after >= len(tag) || tag[after] != '=' {
			from = i + len(name)
			continue
		}
		after++
		for after < len(tag) && (tag[after] == ' ' || tag[after] == '"' || tag[after] == '\'') {
			after++
		}
		end := after
		for end < len(tag) && tag[end] != '"' && tag[end] != '\'' && tag[end] != ';' && tag[end] != ' ' && tag[end] != '>' {
			end++
		}
		return tag[after:end]
	}
}

// asciiLower lowercases A-Z and nothing else, so the result has the same length and the same byte offsets as
// its input. strings.ToLower does not: a Kelvin sign is three bytes and lowercases to one, and Ⱥ is two and
// lowercases to three, so a copy can be shorter or longer than its input. Every scanner above finds a tag in the
// lowered copy and then slices the original with those offsets, so a page whose bytes are not ASCII was a panic,
// or a scan reading the wrong place.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

func isNameByte(b byte) bool {
	return b == '-' || b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// trimLabel keeps the label and drops the quoting, the trailing junk and any parameters after it.
func trimLabel(s string) string {
	s = strings.TrimSpace(strings.TrimLeft(s, `"'`))
	if i := strings.IndexAny(s, `"';, `); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
