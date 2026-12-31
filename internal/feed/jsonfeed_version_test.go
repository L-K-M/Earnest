package feed

import (
	"errors"
	"testing"
)

func jsonFeedWithVersion(version string) string {
	return `{"version":"` + version + `","title":"Example","items":[]}`
}

func TestJSONFeedSupportedVersions(t *testing.T) {
	for _, version := range []string{
		"1.0",
		"1.1",
		"https://jsonfeed.org/version/1",
		"https://jsonfeed.org/version/1.0",
		"https://jsonfeed.org/version/1.1",
		"http://jsonfeed.org/version/1.1",
		"https://jsonfeed.org/version/1.1/",
		"https://jsonfeed.org/version/1.2",
		"  HTTPS://JSONFEED.ORG/version/1.10/  ",
		"jsonfeed.org/version/1",
		"//jsonfeed.org/version/1.1",
		"https://www.jsonfeed.org/version/1",
	} {
		t.Run("valid "+version, func(t *testing.T) {
			if _, err := Parse([]byte(jsonFeedWithVersion(version)), ParseOptions{}); err != nil {
				t.Fatalf("Parse rejected supported version %q: %v", version, err)
			}
		})
	}
}

func TestJSONFeedRejectsUnsupportedVersions(t *testing.T) {
	for _, version := range []string{
		"https://jsonfeed.org/version/2",
		"https://jsonfeed.org/version/10",
		"https://jsonfeed.org/version/1.1/extra",
		"https://jsonfeed.org/version/1.1?version=2",
		"https://jsonfeed.org.evil.test/version/1.1",
		"https://notjsonfeed.org/version/1.1",
		"https://evil.test/?next=jsonfeed.org/version/1.1",
		"ftp://jsonfeed.org/version/1.1",
	} {
		t.Run("invalid "+version, func(t *testing.T) {
			_, err := Parse([]byte(jsonFeedWithVersion(version)), ParseOptions{})
			if !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("Parse error = %v, want ErrUnsupportedFormat for %q", err, version)
			}
		})
	}
}
