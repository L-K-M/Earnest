package store

import "strings"

// searchConfigs lists every text search configuration entry_search_config
// (migration 0001) can return. Keep the two in step: SearchPrefilter may only
// leave out entries that no listed configuration matches.
var searchConfigs = [...]string{"english", "german", "french", "spanish", "italian", "portuguese", "dutch", "russian", "simple"}

// SearchPrefilter returns a tsquery expression for the query text bound to
// param, a placeholder such as "$2" that is pasted into the SQL as is, so it
// must never carry the text itself. Every entry matching the text in its own
// language also matches the expression. An entry's
// search vector is built with its language's configuration, so the exact
// predicate, search_vector @@ websearch_to_tsquery(entry_search_config(...),
// query), depends on each row and cannot use the entries_search GIN index.
// This one is the union of the distinct queries the listed configurations
// produce, of which an entry's own is one. It is an uncorrelated sub-select,
// so Postgres computes it once per search and can look it up in the index;
// callers keep the exact predicate as a recheck, so results do not change.
func SearchPrefilter(param string) string {
	configs := make([]string, len(searchConfigs))
	for i, config := range searchConfigs {
		configs[i] = "pg_catalog." + config
	}
	return "(SELECT coalesce(string_agg(DISTINCT '('||q::text||')',' | '),'')::tsquery FROM unnest('{" + strings.Join(configs, ",") +
		"}'::regconfig[]) AS config,LATERAL websearch_to_tsquery(config," + param + ") AS q WHERE numnode(q)>0)"
}
