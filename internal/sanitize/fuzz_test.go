package sanitize

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

//go:embed testdata/hostile_seeds.jsonl
var hostileSeedData embed.FS

func hostileSeeds(t testing.TB) []string {
	t.Helper()
	data, err := hostileSeedData.ReadFile("testdata/hostile_seeds.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var seeds []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var seed string
		if err := json.Unmarshal([]byte(line), &seed); err != nil {
			t.Fatal(err)
		}
		seeds = append(seeds, seed)
	}
	if len(seeds) != 400 {
		t.Fatalf("hostile seeds = %d, want 400", len(seeds))
	}
	return seeds
}

// sanitizeBase is an ordinary article URL; relative references resolve against it.
func sanitizeBase(t testing.TB) *url.URL {
	t.Helper()
	base, err := url.Parse("https://example.test/articles/one")
	if err != nil {
		t.Fatal(err)
	}
	return base
}

// assertSanitizedTree checks the invariants stored content relies on:
//
//   - the output is a fixed point when sanitised again and when parsed and
//     rendered again as a document;
//   - every element and attribute is on the allowlist, with no comments,
//     doctype, foreign namespaces or generated attributes beyond the fixed
//     link and image safety attributes;
//   - no element or attribute carries a name outside the explicit sets.
func assertSanitizedTree(t *testing.T, base *url.URL, output string) {
	t.Helper()
	again, err := Sanitize(base, output)
	if err != nil {
		t.Fatalf("sanitising sanitized output: %v", err)
	}
	if again.HTML != output {
		t.Fatalf("Sanitize is not idempotent:\nfirst:  %q\nsecond: %q", output, again.HTML)
	}

	doc, err := html.Parse(strings.NewReader(output))
	if err != nil {
		t.Fatalf("parse sanitized output: %v", err)
	}
	body := findElement(doc, "body")
	if body == nil {
		t.Fatalf("sanitized output has no body: %q", output)
	}
	var rendered bytes.Buffer
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		if err := html.Render(&rendered, child); err != nil {
			t.Fatalf("render parsed output: %v", err)
		}
	}
	reparsed, err := html.Parse(strings.NewReader(rendered.String()))
	if err != nil {
		t.Fatalf("re-parse rendered output: %v", err)
	}
	reparsedBody := findElement(reparsed, "body")
	if reparsedBody == nil || canonicalTree(body) != canonicalTree(reparsedBody) {
		t.Fatalf("parse-render-parse changed the tree:\noutput: %q\nrender: %q", output, rendered.String())
	}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			return
		case html.ElementNode:
			if _, ok := allowedElements[n.Data]; !ok {
				t.Fatalf("element %q is not allowed", n.Data)
			}
			if n.Namespace != "" {
				t.Fatalf("element %q carries namespace %q", n.Data, n.Namespace)
			}
			allowedAttrs := map[string]bool{"dir": true, "lang": true}
			for _, name := range elementAttrs[n.Data] {
				allowedAttrs[name] = true
			}
			switch n.Data {
			case "a":
				allowedAttrs["target"] = true
				allowedAttrs["rel"] = true
			case "img":
				allowedAttrs["loading"] = true
				allowedAttrs["referrerpolicy"] = true
			}
			seen := make(map[string]bool)
			for _, attr := range n.Attr {
				if attr.Namespace != "" {
					t.Fatalf("attribute %q carries namespace %q", attr.Key, attr.Namespace)
				}
				// A bounded anchor name is inert. Whether ids are kept at all
				// is the sanitizer's choice.
				anchor := attr.Key == "id" && anchorName.MatchString(attr.Val)
				if !allowedAttrs[attr.Key] && !anchor {
					t.Fatalf("attribute %q on %q is not allowed", attr.Key, n.Data)
				}
				if seen[attr.Key] {
					t.Fatalf("attribute %q appears twice on %q", attr.Key, n.Data)
				}
				seen[attr.Key] = true
			}
		default:
			t.Fatalf("unexpected node type %d in sanitized output", n.Type)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		walk(child)
	}
}

// anchorName is the widest shape an id may have in sanitized output: a letter,
// then at most 63 letters, digits and "_-.:".
var anchorName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]{0,63}$`)

func TestSanitizeHostileCorpusInvariants(t *testing.T) {
	base := sanitizeBase(t)
	for i, input := range hostileSeeds(t) {
		doc, err := Sanitize(base, input)
		if err != nil {
			if errors.Is(err, ErrUnstable) {
				continue
			}
			t.Fatalf("seed %d: %v", i, err)
		}
		assertSanitizedTree(t, base, doc.HTML)
	}
}

// canonicalTree renders a node's element and text structure with attributes
// sorted by name, so two parses compare equal regardless of attribute order.
func canonicalTree(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString("t(")
			b.WriteString(n.Data)
			b.WriteString(")")
		case html.ElementNode:
			b.WriteString("<")
			b.WriteString(n.Data)
			attrs := slices.Clone(n.Attr)
			slices.SortFunc(attrs, func(a, b html.Attribute) int {
				if a.Namespace != b.Namespace {
					return strings.Compare(a.Namespace, b.Namespace)
				}
				if a.Key != b.Key {
					return strings.Compare(a.Key, b.Key)
				}
				return strings.Compare(a.Val, b.Val)
			})
			for _, attr := range attrs {
				b.WriteString(" ")
				b.WriteString(attr.Namespace)
				b.WriteString(":")
				b.WriteString(attr.Key)
				b.WriteString("=")
				b.WriteString(attr.Val)
			}
			b.WriteString(">")
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			b.WriteString("</")
			b.WriteString(n.Data)
			b.WriteString(">")
		default:
			b.WriteString("?")
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walk(child)
	}
	return b.String()
}
