package feed

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

// decodeToUTF8 converts data to UTF-8. An explicit HTTP charset wins over the
// BOM and XML declaration. Otherwise valid UTF-8 is preserved, with HTML
// charset sniffing as a fallback for undeclared legacy encodings. The output
// is capped because some encodings expand up to four bytes per input byte.
func decodeToUTF8(data []byte, httpCharset string, maxDecoded int64) ([]byte, error) {
	r, err := utf8Reader(data, httpCharset)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	out, err := io.ReadAll(io.LimitReader(r, maxDecoded+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if int64(len(out)) > maxDecoded {
		return nil, ErrTooLarge
	}
	out = trimBOM(out)
	return neutraliseXMLDeclaration(out), nil
}

// utf8Reader prefers HTTP, BOM and XML encodings, in that order. Unknown
// labels fall through so a bogus declaration cannot make the parse fail.
func utf8Reader(data []byte, httpCharset string) (io.Reader, error) {
	r := bytes.NewReader(data)
	if label := charsetLabel(httpCharset); label != "" {
		if decoded, err := charset.NewReaderLabel(label, r); err == nil {
			return decoded, nil
		}
	}
	if enc, _, certain := charset.DetermineEncoding(data, ""); certain {
		// Without an HTTP header, only a BOM makes this result certain.
		return enc.NewDecoder().Reader(r), nil
	}
	if declaration := xmlEncodingAttr.FindSubmatch(data); declaration != nil {
		quoted := declaration[2]
		label := string(quoted[1 : len(quoted)-1])
		if decoded, err := charset.NewReaderLabel(label, r); err == nil {
			return decoded, nil
		}
	}
	// HTML sniffing only checks 1024 bytes and defaults to windows-1252
	// when they are all ASCII, corrupting any later Unicode feed text.
	if utf8.Valid(data) {
		return r, nil
	}
	return charset.NewReader(r, "")
}

// charsetLabel extracts the encoding label from a Content-Type charset
// parameter or bare label, dropping any parameters.
func charsetLabel(contentType string) string {
	if contentType == "" {
		return ""
	}
	label := strings.TrimSpace(contentType)
	lower := strings.ToLower(label)
	if i := strings.Index(lower, "charset="); i >= 0 {
		label = strings.TrimSpace(label[i+len("charset="):])
	}
	if i := strings.IndexByte(label, ';'); i >= 0 {
		label = strings.TrimSpace(label[:i])
	}
	if len(label) >= 2 && ((label[0] == '"' && label[len(label)-1] == '"') || (label[0] == '\'' && label[len(label)-1] == '\'')) {
		label = label[1 : len(label)-1]
	}
	return label
}

// xmlEncodingAttr matches the encoding pseudo-attribute in an XML declaration
// so the already-converted bytes can be declared as UTF-8. Without this the
// decoder would hand the declaration to CharsetReader and try to re-decode
// UTF-8 bytes as windows-1252.
var xmlEncodingAttr = regexp.MustCompile(`(?i)^(\s*<\?xml[^>]*?)\s+encoding\s*=\s*("[^"]*"|'[^']*')`)

// neutraliseXMLDeclaration rewrites the declaration's encoding to UTF-8.
func neutraliseXMLDeclaration(data []byte) []byte {
	loc := xmlEncodingAttr.FindSubmatchIndex(data)
	if loc == nil {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, data[:loc[3]]...)
	out = append(out, ` encoding="utf-8"`...)
	out = append(out, data[loc[1]:]...)
	return out
}

// rejectDTD refuses DTD and entity declarations. It walks the token stream
// instead of scanning raw bytes, so a literal "<!DOCTYPE" or "<!ENTITY"
// inside a CDATA section, comment or escaped text is character data, not a
// declaration, and does not reject the document: publishers wrap whole HTML
// pages in CDATA, doctype included. Go's decoder never expands entities
// beyond the five predefined ones, but rejecting the declarations outright
// removes any dependence on that behaviour and keeps external entity
// references from being interpreted by future readers of the code.
//
// data must already be decoded to UTF-8. A parse error is not reported here;
// the real parse that follows reports it.
func rejectDTD(data []byte, deadline time.Time) error {
	dec := newXMLDecoder(data)
	tokens := 0
	for {
		if tokens%parseCheckInterval == 0 && !deadline.IsZero() && time.Now().After(deadline) {
			return ErrParseTimeout
		}
		tok, err := dec.Token()
		tokens++
		if err != nil {
			return nil
		}
		if d, ok := tok.(xml.Directive); ok && isDTDDeclaration(string(d)) {
			return ErrDTD
		}
	}
}

// isDTDDeclaration reports whether a directive's text is a DOCTYPE or a
// standalone ENTITY declaration. The internal subset of a DOCTYPE arrives
// inside its one directive token, so the DOCTYPE prefix covers the ENTITY,
// ELEMENT and ATTLIST declarations it contains.
func isDTDDeclaration(s string) bool {
	upper := strings.ToUpper(strings.TrimSpace(s))
	return strings.HasPrefix(upper, "DOCTYPE") || strings.HasPrefix(upper, "ENTITY")
}
