package feed

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// dateLayouts covers the RSS and Atom families plus the common drift seen in
// the wild: missing zone, missing seconds, full weekday names, single-digit
// days and year-only stamps. Layouts are tried in order; the first success
// wins. All results are normalised to UTC so hashes and comparisons do not
// depend on the host time zone.
var dateLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	time.ANSIC,
	time.UnixDate,
	time.RubyDate,
	"Mon Jan 02 15:04:05 -0700 2006",
	"Mon Jan _2 15:04:05 -0700 2006",
	"Mon, 02 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 02 Jan 2006 15:04:05 MST",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04:05",
	"Mon, 2 Jan 2006 15:04:05",
	"Mon, 2 Jan 2006 15:04 -0700",
	"Mon, 2 Jan 2006 15:04 MST",
	"Mon, 2 Jan 2006 15:04",
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04 -0700",
	"2 Jan 2006 15:04",
	"02 Jan 2006 15:04:05 MST",
	"02 Jan 2006 15:04 MST",
	"Jan 2, 2006",
	"January 2, 2006",
	"Monday, January 2, 2006",
	"Monday, 2 January 2006",
	"2 Jan 2006",
	"02 January 2006",
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
	"2006-01",
	"2006",
	"2006/01/02",
}

// namedZones maps the zone abbreviations real feeds use to fixed offsets, so
// a parsed time never depends on the host time zone: without this, Go resolves
// an unknown abbreviation against the host zone (offset 0 on the UTC Docker
// image, the host offset elsewhere), and common European/Asian feeds came out
// wrong and machine-dependent. Ambiguous names take their most common global
// meaning: CST is US Central, IST is India. Month and weekday names are never
// keys, so the matcher cannot corrupt them.
var namedZones = map[string]string{
	// Universal and Europe.
	"UTC": "+0000", "GMT": "+0000", "UT": "+0000",
	"WET": "+0000", "WEST": "+0100",
	"CET": "+0100", "CEST": "+0200",
	"EET": "+0200", "EEST": "+0300",
	"MSK": "+0300", "MSD": "+0400",
	"BST": "+0100",
	"WAT": "+0100", "CAT": "+0200", "SAST": "+0200", "EAT": "+0300", "TRT": "+0300",
	// North America.
	"EST": "-0500", "EDT": "-0400",
	"CST": "-0600", "CDT": "-0500",
	"MST": "-0700", "MDT": "-0600",
	"PST": "-0800", "PDT": "-0700",
	"AKST": "-0900", "AKDT": "-0800",
	"HST": "-1000", "HAST": "-1000", "HDT": "-0900",
	"NST": "-0330", "NDT": "-0230",
	// South America.
	"BRT": "-0300", "BRST": "-0200",
	"ART": "-0300", "CLT": "-0400", "CLST": "-0300",
	// Asia-Pacific.
	"IST": "+0530",
	"ICT": "+0700", "WIB": "+0700",
	"HKT": "+0800", "SGT": "+0800", "AWST": "+0800",
	"JST": "+0900", "KST": "+0900",
	"ACST": "+0930", "ACDT": "+1030",
	"AEST": "+1000", "AEDT": "+1100",
	"NZST": "+1200", "NZDT": "+1300",
}

var (
	// namedZoneRE matches one zone abbreviation from namedZones. Keys are
	// sorted longest first so CEST matches before CET.
	namedZoneRE   = buildNamedZoneRE()
	gmtOffsetRE   = regexp.MustCompile(`(?i)\b(?:GMT|UTC)\s*([+-][0-9]{2}:?[0-9]{2})\b`)
	parenTailRE   = regexp.MustCompile(`\s*\([^()]*\)\s*$`)
	epochSecsRE   = regexp.MustCompile(`^[0-9]{10}$`)
	epochMillisRE = regexp.MustCompile(`^[0-9]{13}$`)
	// weekdayCommaRE matches a leading weekday token, optionally ending in a
	// full stop, followed by a comma, so a month name ("Jan 2, 2006") is never
	// stripped. Only used as a fallback after every layout failed.
	weekdayCommaRE = regexp.MustCompile(`^[\p{L}]{2,10}\.?,\s*`)
)

// buildNamedZoneRE compiles the alternation from the map keys, longest first,
// so the matcher and the table cannot drift apart.
func buildNamedZoneRE() *regexp.Regexp {
	keys := make([]string, 0, len(namedZones))
	for k := range namedZones {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return regexp.MustCompile(`(?i)\b(` + strings.Join(keys, "|") + `)\b`)
}

// parseDate returns the parsed instant or nil when raw is empty or matches no
// known layout. Unparseable dates are absent rather than zero, because a zero
// time would sort before everything and masquerade as a real publication
// date. Future dates are kept; they are display-only.
func parseDate(raw string) *time.Time {
	s := normalizeDateInput(raw)
	if s == "" {
		return nil
	}
	if epochSecsRE.MatchString(s) {
		sec, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			t := time.Unix(sec, 0).UTC()
			return &t
		}
	}
	if epochMillisRE.MatchString(s) {
		ms, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			t := time.UnixMilli(ms).UTC()
			return &t
		}
	}
	for _, layout := range dateLayouts {
		t, err := time.Parse(layout, s)
		if err == nil {
			t = t.UTC()
			return &t
		}
	}
	// A leading weekday the layouts do not recognise makes every weekday
	// layout fail: Go only knows English weekday names, but feeds in other
	// languages send localized ones (German "Fr,", "Mo,") and some English
	// feeds send a wrong weekday. Go ignores weekday consistency when it
	// recognises the name, so retry with a leading "Word," stripped; layouts
	// without a weekday then match.
	if stripped := weekdayCommaRE.ReplaceAllString(s, ""); stripped != s {
		for _, layout := range dateLayouts {
			t, err := time.Parse(layout, stripped)
			if err == nil {
				t = t.UTC()
				return &t
			}
		}
	}
	return nil
}

// normalizeDateInput trims, unquotes, collapses whitespace, folds the ISO T
// and Z separators to upper case, drops parenthetical annotations and rewrites
// named zones to numeric offsets.
func normalizeDateInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			s = s[1 : len(s)-1]
		}
	}
	s = collapseWS(s)
	s = parenTailRE.ReplaceAllString(s, "")

	// ISO allows lower-case t and z; Go's layouts are case-sensitive.
	if len(s) > 10 && s[10] == 't' {
		s = s[:10] + "T" + s[11:]
	}
	if strings.HasSuffix(s, "z") {
		s = s[:len(s)-1] + "Z"
	}

	s = gmtOffsetRE.ReplaceAllStringFunc(s, func(m string) string {
		sub := gmtOffsetRE.FindStringSubmatch(m)
		return strings.ReplaceAll(sub[1], ":", "")
	})
	s = namedZoneRE.ReplaceAllStringFunc(s, func(m string) string {
		return namedZones[strings.ToUpper(m)]
	})
	return s
}
