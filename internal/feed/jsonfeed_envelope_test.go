package feed

import (
	"errors"
	"testing"
)

func TestJSONFeedReadsOnlyFirstObject(t *testing.T) {
	const document = `{"version":"https://jsonfeed.org/version/1.1","title":"Example","items":[{"id":"first"}]}`
	// Publishers can append cache comments. Neither the comment nor a second
	// object should discard the readable feed or contribute extra entries.
	for _, suffix := range []string{" \n\t", "\n<!-- cached -->", ` {"items":[{"id":"second"}]}`} {
		feed, err := Parse([]byte(document+suffix), ParseOptions{})
		if err != nil {
			t.Fatalf("suffix %q: %v", suffix, err)
		}
		if feed.Title != "Example" || len(feed.Items) != 1 || feed.Items[0].GUID != "first" {
			t.Fatalf("suffix %q changed the feed: %+v", suffix, feed)
		}
	}
}

func TestJSONFeedRepeatedItemsShareLimit(t *testing.T) {
	document := `{"version":"https://jsonfeed.org/version/1.1","items":[{"id":"a"}],"items":[{"id":"b"}]}`
	_, err := Parse([]byte(document), ParseOptions{Limits: Limits{MaxItems: 1}})
	if !errors.Is(err, ErrTooManyItems) {
		t.Fatalf("Parse error = %v, want ErrTooManyItems", err)
	}
}
