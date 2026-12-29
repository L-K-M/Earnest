import {useState} from 'react'
import type {Entry} from './reader'
import {LAST_VISIT_FALLBACK_MS} from './lastVisit'

// The tide line marks where this visit's river meets the one the reader
// left: above the line, articles that arrived after the previous visit
// ended; below it, articles that were already there. It is a visit marker,
// not a read marker, so it is deliberately per device and never synced.
//
// The boundary is computed once per list and then frozen to an entry id, so
// the line never moves while somebody reads: articles arriving above grow
// the list the way they always did, and the line stays with its article.

// A return within two minutes is a reload, not a visit: the reader just saw
// this list, and a line would only be noise. A visit of two minutes itself
// is fine — the recorded visit is the END of the previous one (the
// heartbeat keeps it fresh), so the next visit still gets an honest line.
export const TIDE_MIN_GAP_MS = 2 * 60 * 1000

// Only views whose list is the flow of incoming articles, in arrival order.
// Shelves (later, kept, done) collect articles by the reader's choices, not
// by arrival, and the edition groups by feed, so no single time boundary is
// honest there.
const TIDE_VIEWS = new Set(['all', 'today', 'feed', 'folder', 'label'])

export function tideLineEnabled(kind: string): boolean {
  return TIDE_VIEWS.has(kind)
}

// The id of the first entry (newest first) that was already here when the
// previous visit ended — the line renders above that entry. Null when no
// line is honest: a reload, a first visit, nothing new above, or nothing
// old below in the pages loaded so far (the caller then tries again when
// more pages arrive).
export function tideBoundary(entries: Entry[], since: string, sessionStart: string): number | null {
  const sinceTime = Date.parse(since)
  const startTime = Date.parse(sessionStart)
  if (Number.isNaN(sinceTime) || Number.isNaN(startTime)) return null
  const gap = startTime - sinceTime
  if (gap < TIDE_MIN_GAP_MS) return null
  // visitWindow falls back to exactly one day when no visit is recorded
  // (first visit, blocked storage, corrupt or future timestamp). A first
  // visit has no "before" to mark, so no line. A returning reader whose
  // last visit was exactly 24 hours ago also gets no line — the safe
  // direction.
  if (gap === LAST_VISIT_FALLBACK_MS) return null
  // Entries are newest first and first_seen_at follows the server's seq
  // order, so the first entry that predates the visit window is the
  // boundary. An unreadable timestamp counts as old: the line never claims
  // an article is new without evidence.
  for (let index = 0; index < entries.length; index++) {
    const seen = Date.parse(entries[index].first_seen_at)
    if (Number.isNaN(seen) || seen <= sinceTime) {
      return index > 0 ? entries[index].id : null
    }
  }
  return null
}

// Freezes the boundary per list scope. The render-phase adjustment mirrors
// the list's own admission snapshot: React re-renders before committing, so
// the boundary row's first committed render already carries the line and
// nothing below it ever shifts.
export function useTideBoundary(entries: Entry[], since: string, sessionStart: string, scope: string, enabled: boolean): number | null {
  const [tide, setTide] = useState<{scope: string; id: number | null}>({scope, id: null})
  if (!enabled) return null
  if (tide.scope !== scope) {
    setTide({scope, id: null})
    return null
  }
  if (tide.id === null && entries.length > 0) {
    const id = tideBoundary(entries, since, sessionStart)
    if (id !== null) setTide({scope, id})
  }
  return tide.id
}

// One quiet rule with one word, in the voice of a small newspaper. The word
// labels the older side; the new side needs no label — it is simply what
// came since the reader last looked.
export function TideLine() {
  return <div className="tide-line" role="separator" aria-label="Earlier articles"><span aria-hidden="true">Earlier</span></div>
}
