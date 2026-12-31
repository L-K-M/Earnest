package feed

import (
	"errors"
	"strings"
	"testing"
)

// A JSON feed may legitimately store a literal "<!DOCTYPE html>" in article
// text (a cached HTML page, for example). JSON cannot declare a DTD, and
// before format detection moved ahead of the DTD check the XML token walk
// misread the literal as a declaration and rejected the document.
func TestParseJSONWithLiteralDoctype(t *testing.T) {
	t.Parallel()

	doc := `{
	  "version": "https://jsonfeed.org/version/1.1",
	  "title": "Doctype inside JSON",
	  "items": [
	    {
	      "id": "1",
	      "url": "https://example.com/1",
	      "title": "Cached page",
	      "content_html": "<!DOCTYPE html><html><body><p>Whole page cached</p></body></html>"
	    }
	  ]
	}`
	f, err := Parse([]byte(doc), ParseOptions{BaseURL: "https://example.com/feed.json"})
	if err != nil {
		t.Fatalf("Parse error = %v, want nil (a JSON string is not an XML DTD)", err)
	}
	if len(f.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(f.Items))
	}
	if !strings.Contains(f.Items[0].ContentHTML, "Whole page cached") {
		t.Errorf("content = %q, want it to contain %q", f.Items[0].ContentHTML, "Whole page cached")
	}
}

// XML keeps DTD rejection after the DTD scan moved behind format detection,
// for both a standalone DOCTYPE and one with an internal subset.
func TestParseXMLDTDDetectionPreserved(t *testing.T) {
	t.Parallel()

	docs := []string{
		`<?xml version="1.0"?><!DOCTYPE rss><rss version="2.0"><channel><title>t</title></channel></rss>`,
		`<?xml version="1.0"?><!DOCTYPE rss [<!ENTITY x "y">]><rss version="2.0"><channel><title>t</title></channel></rss>`,
	}
	for _, doc := range docs {
		if _, err := Parse([]byte(doc), ParseOptions{}); !errors.Is(err, ErrDTD) {
			t.Errorf("error = %v, want ErrDTD for %q", err, doc)
		}
	}
}
