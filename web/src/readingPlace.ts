// The reading place is kept per account and article on this device, so
// closing, reopening or reloading an article returns to the words the reader
// left. The anchor names a text character (or an element) inside the article
// frame and the vertical offset it had at the top of the pane; the pixel top
// is the fallback when the frame cannot resolve the anchor.
//
// Stored values are untrusted: every field is checked and bounded on load,
// and the frame validates the anchor again before resolving it.
export type ReadingAnchor = {kind: 'text' | 'element'; path: number[]; offset: number; bias: number}
export type ReadingPlace = {top: number; anchor: ReadingAnchor | null; at: number}

export const PLACE_PREFIX = 'earnest.place.'
const MAX_ENTRIES = 100
const MAX_PATH = 64
const MAX_PATH_INDEX = 100_000
const MAX_TEXT_OFFSET = 10_000_000
const MAX_BIAS = 1_000_000
const MAX_TOP = 1_000_000_000

function placeKey(userID: number, entryID: number): string {
  return `${PLACE_PREFIX}${userID}.${entryID}`
}

export function normalizeAnchor(value: unknown): ReadingAnchor | null {
  if (!value || typeof value !== 'object') return null
  const record = value as Record<string, unknown>
  if (record.kind !== 'text' && record.kind !== 'element') return null
  if (!Array.isArray(record.path) || record.path.length === 0 || record.path.length > MAX_PATH) return null
  const path: number[] = []
  for (const step of record.path) {
    if (typeof step !== 'number' || !Number.isInteger(step) || step < 0 || step > MAX_PATH_INDEX) return null
    path.push(step)
  }
  const offset = record.kind === 'text' ? record.offset : 0
  if (typeof offset !== 'number' || !Number.isInteger(offset) || offset < 0 || offset > MAX_TEXT_OFFSET) return null
  if (typeof record.bias !== 'number' || !Number.isFinite(record.bias) || Math.abs(record.bias) > MAX_BIAS) return null
  return {kind: record.kind, path, offset, bias: record.bias}
}

export function loadPlace(userID: number, entryID: number): ReadingPlace | undefined {
  if (!(userID > 0) || !(entryID > 0)) return undefined
  try {
    const raw = localStorage.getItem(placeKey(userID, entryID))
    if (!raw) return undefined
    const value: unknown = JSON.parse(raw)
    if (!value || typeof value !== 'object') return undefined
    const record = value as Record<string, unknown>
    if (typeof record.top !== 'number' || !Number.isFinite(record.top) || record.top < 0 || record.top > MAX_TOP) return undefined
    const at = typeof record.at === 'number' && Number.isFinite(record.at) && record.at > 0 ? record.at : 0
    return {top: Math.round(record.top), anchor: normalizeAnchor(record.anchor), at}
  } catch {
    return undefined
  }
}

export function savePlace(userID: number, entryID: number, top: number, anchor: ReadingAnchor | null): void {
  if (!(userID > 0) || !(entryID > 0)) return
  if (!Number.isFinite(top) || top < 0 || top > MAX_TOP) return
  try {
    localStorage.setItem(placeKey(userID, entryID), JSON.stringify({top: Math.round(top), anchor: normalizeAnchor(anchor), at: Date.now()}))
    prune(userID)
  } catch { /* Storage can be full or disabled; the reader still works. */ }
}

function prune(userID: number): void {
  const prefix = `${PLACE_PREFIX}${userID}.`
  const saved: {key: string; at: number}[] = []
  for (let index = 0; index < localStorage.length; index += 1) {
    const key = localStorage.key(index)
    if (!key?.startsWith(prefix)) continue
    let at = 0
    try {
      const value: unknown = JSON.parse(localStorage.getItem(key) ?? 'null')
      if (value && typeof value === 'object' && typeof (value as Record<string, unknown>).at === 'number') at = (value as {at: number}).at
    } catch { /* Count unreadable entries as oldest. */ }
    saved.push({key, at})
  }
  if (saved.length <= MAX_ENTRIES) return
  saved.sort((a, b) => a.at - b.at)
  for (const old of saved.slice(0, saved.length - MAX_ENTRIES)) localStorage.removeItem(old.key)
}

export function clearReadingPlaces(): void {
  try {
    const stale: string[] = []
    for (let index = 0; index < localStorage.length; index += 1) {
      const key = localStorage.key(index)
      if (key?.startsWith(PLACE_PREFIX)) stale.push(key)
    }
    for (const key of stale) localStorage.removeItem(key)
  } catch { /* Storage is unavailable; there is nothing to clear. */ }
}
