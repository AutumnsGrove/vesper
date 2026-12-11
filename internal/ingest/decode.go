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
// The order is deliberate: the page's own claim first, then the bytes. x/net/html's own sniffing reads only
// the first 1,024 bytes, so a page whose <meta charset> sits below a few long <script> tags is read as
// windows-1252 and arrives as mojibake; a real recipe page did exactly that. An XHTML document that declares
// Shift_JIS inside <?xml ...?> is not read at all by that sniffer, and a Japanese novel did exactly that.
//
// So: the header's charset, then a BOM, then a declaration in the document, then trust a body that is
// already valid UTF-8, and only then the standards-defined sniff as a last resort.
func decodeBody(body []byte, contentType string) []byte {
	if enc := labelEncoding(charsetFromContentType(contentType)); enc != nil {
		return decodeWith(enc, body)
	}
	if len(body) >= 3 && body[0] == 0xEF && body[1] == 0xBB && body[2] == 0xBF {
		return body[3:]
	}
	if enc := bomEncoding(body); enc != nil {
		return decodeWith(enc, body)
	}
	head := body
	if len(head) > 4096 {
		head = head[:4096]
	}
	if enc := labelEncoding(declaredPageCharset(head)); enc != nil {
		return decodeWith(enc, body)
	}
	if utf8.Valid(body) {
		return body
	}
	enc, _, _ := charset.DetermineEncoding(body, contentType)
	return decodeWith(enc, body)
}

// decodeWith falls back to the bytes as they arrived when the decoder refuses them, because half a page of
// text is better than a link that answers nothing.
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

// labelEncoding turns a WHATWG label ("utf-8", "ISO-8859-1", "shift_jis") into its encoding. A UTF-8 label
// returns nil, because the bytes are already the answer.
func labelEncoding(label string) encoding.Encoding {
	label = strings.TrimSpace(strings.ToLower(label))
	if label == "" || label == "utf-8" || label == "utf8" || label == "us-ascii" || label == "ascii" {
		return nil
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		return nil
	}
	return enc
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
	lower := strings.ToLower(contentType)
	i := strings.Index(lower, "charset=")
	if i < 0 {
		return ""
	}
	return trimLabel(contentType[i+len("charset="):])
}

// declaredPageCharset reads the charset a document claims for itself: the XML declaration on an XHTML file, or a
// <meta> in the head. Only the first 4096 bytes are read, which is more than the standard's 1,024 and enough
// for every page seen so far.
func declaredPageCharset(head []byte) string {
	s := string(head)
	if i := strings.Index(s, "<?xml"); i >= 0 && i < 16 {
		if j := strings.Index(s[i:], "?>"); j > 0 {
			if v := attrValue(s[i:i+j], "encoding"); v != "" {
				return v
			}
		}
	}
	rest := s
	for {
		i := strings.Index(strings.ToLower(rest), "<meta")
		if i < 0 {
			return ""
		}
		rest = rest[i:]
		j := strings.Index(rest, ">")
		if j < 0 {
			return ""
		}
		tag := rest[:j]
		if v := attrValue(tag, "charset"); v != "" {
			return v
		}
		if v := attrValue(tag, "content"); v != "" {
			if k := strings.Index(strings.ToLower(v), "charset="); k >= 0 {
				return trimLabel(v[k+len("charset="):])
			}
		}
		rest = rest[j:]
	}
}

// attrValue finds `name=value` in a tag, with or without quotes, and returns the value unquoted.
func attrValue(tag, name string) string {
	lower := strings.ToLower(tag)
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
