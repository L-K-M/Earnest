package feed

import (
	"errors"
	"testing"
)

func TestJSONFeedRejectsTrailingContent(t *testing.T) {
	const document = `{"version":"https://jsonfeed.org/version/1.1","title":"Example","items":[]}`
	for _, tc := range []struct {
		name   string
		suffix string
	}{
		{name: "garbage", suffix: "garbage"},
		{name: "second object", suffix: ` {"items":[]}`},
		{name: "closing bracket", suffix: "]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(document+tc.suffix), ParseOptions{})
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("Parse error = %v, want ErrMalformed", err)
			}
		})
	}

	feed, err := Parse([]byte(document+" \n\t"), ParseOptions{})
	if err != nil {
		t.Fatalf("trailing whitespace rejected: %v", err)
	}
	if feed.Title != "Example" {
		t.Fatalf("title = %q", feed.Title)
	}
}

func TestJSONFeedRejectsDuplicateItemsArray(t *testing.T) {
	document := `{"version":"https://jsonfeed.org/version/1.1","items":[],"items":[{"id":"ignored"}]}`
	_, err := Parse([]byte(document), ParseOptions{})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("Parse error = %v, want ErrMalformed", err)
	}
}
