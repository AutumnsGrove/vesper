package ingest

import (
	"bytes"
	"fmt"
	"io"
	"strings"
)

// charset keeps the spike to one new dependency.
//
// encoding/xml calls CharsetReader only when a package document declares an encoding that is not
// UTF-8, and old epubs do declare ISO-8859-1. golang.org/x/text/encoding/htmlindex would answer this in
// one line, but that is a second module for a table of 32 characters, so here is the table. Anything
// not listed is refused rather than guessed.
var cp1252High = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

func charsetReader(label string, input io.Reader) (io.Reader, error) {
	lower := strings.ToLower(strings.TrimSpace(label))
	switch lower {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return input, nil
	case "iso-8859-1", "iso8859-1", "latin1", "windows-1252", "cp1252":
		body, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		return bytes.NewReader(toUTF8(body)), nil
	}
	return nil, fmt.Errorf("charset %q is not supported", label)
}

// toUTF8 widens single-byte text as windows-1252, including the bytes a document labelled "iso-8859-1"
// carries. That is not an approximation: the WHATWG encoding standard says the iso-8859-1 label means
// windows-1252, and every browser has decoded it that way for years. Strict latin-1 would turn the curly
// quotes and dashes a real book uses (0x80 to 0x9F) into C1 control characters, which would then reach
// the reading pane and the voice chain as invisible junk.
func toUTF8(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b))
	for _, c := range b {
		switch {
		case c < 0x80:
			out.WriteByte(c)
		case c < 0xA0:
			out.WriteRune(cp1252High[c-0x80])
		default:
			out.WriteRune(rune(c))
		}
	}
	return out.Bytes()
}

// declaredCharset reads the encoding an XHTML document declares in its first bytes, the way a browser
// sniffs it. It is what lets a latin-1 chapter reach the tokenizer as UTF-8.
func declaredCharset(body []byte) string {
	head := body
	if len(head) > 1024 {
		head = head[:1024]
	}
	lower := strings.ToLower(string(head))
	i := strings.Index(lower, "charset=")
	if i < 0 {
		return ""
	}
	rest := lower[i+len("charset="):]
	rest = strings.TrimLeft(rest, `"' `)
	end := strings.IndexAny(rest, `"';> `)
	if end < 0 {
		end = len(rest)
	}
	return rest[:end]
}

// decodeXHTML converts a content document to UTF-8 when it says it is not.
func decodeXHTML(body []byte) []byte {
	switch label := declaredCharset(body); label {
	case "", "utf-8", "utf8":
		return body
	case "iso-8859-1", "iso8859-1", "latin1", "windows-1252", "cp1252":
		return toUTF8(body)
	default:
		return body
	}
}
