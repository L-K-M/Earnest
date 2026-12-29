import type {Entry as SyncEntry, State as SyncState} from './sync/types'

// A kept article as the local sync copy knows it: no network involved, so the
// pick works offline exactly like the rest of the river. The copy holds the
// bootstrap window (the last 90 days by default), which is also the honest
// limit of what can be picked.
export type KeptCandidate = {
  id: number
  /** When the article was kept, as epoch milliseconds; 0 when unknown. */
  keptAt: number
  /** True when the article was opened (or otherwise touched) after being kept. */
  openedSince: boolean
}

// keptCandidates reads the device's local copy: every cached entry whose kept
// register is set and that is not deleted. "Opened since" compares the seen
// register's timestamp with the kept one — opening an article writes seen with
// a fresh timestamp, so an article read again after being kept stops being a
// candidate for the reread preference. A deliberate unread mark also writes
// seen and counts as touched; that is the honest simplification.
export function keptCandidates(
  entries: Pick<SyncEntry, 'id' | 'deleted'>[],
  state: (id: bigint) => Pick<SyncState, 'kept' | 'seen'>,
): KeptCandidate[] {
  const out: KeptCandidate[] = []
  for (const entry of entries) {
    if (entry.deleted) continue
    const s = state(entry.id)
    if (s.kept.value !== 'true') continue
    out.push({
      id: Number(entry.id),
      keptAt: s.kept.occurredAt,
      openedSince: s.seen.occurredAt > s.kept.occurredAt,
    })
  }
  return out
}

// How many of the longest-kept candidates the random pick draws from. Old
// enough that forgotten articles come back, small enough that the pick stays
// a pick and not a tour of the whole shelf.
const PICK_POOL = 25

// pickKept prefers what was kept long ago and not opened since: among those
// candidates it draws uniformly from the PICK_POOL longest-kept. When every
// kept article has been opened since, it falls back to the same rule over all
// kept candidates, so the shelf always answers.
export function pickKept(candidates: KeptCandidate[], random: () => number): KeptCandidate | null {
  if (candidates.length === 0) return null
  const unopened = candidates.filter(candidate => !candidate.openedSince)
  const pool = (unopened.length > 0 ? unopened : candidates)
    .slice()
    .sort((a, b) => a.keptAt - b.keptAt)
    .slice(0, PICK_POOL)
  return pool[Math.floor(random() * pool.length)] ?? null
}

// The date a pick says when it opens, in the reader's locale: "3 March", with
// the year added when the keep did not happen this year.
export function keptDateLabel(keptAt: number, now: Date = new Date()): string {
  if (!keptAt) return ''
  const kept = new Date(keptAt)
  if (Number.isNaN(kept.getTime())) return ''
  const sameYear = kept.getFullYear() === now.getFullYear()
  return kept.toLocaleDateString(undefined, sameYear ? {day: 'numeric', month: 'long'} : {day: 'numeric', month: 'long', year: 'numeric'})
}
