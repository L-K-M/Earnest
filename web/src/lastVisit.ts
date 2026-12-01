// Today's "While you were out" asks the server for agent changes since the
// last visit. A first visit has no stored time, and treating that as the
// epoch would page through an agent's whole history. Until a visit is
// recorded, look back one day, matching the native clients' window.
export const LAST_VISIT_FALLBACK_MS = 24 * 60 * 60 * 1000
// A long-lived tab refreshes the recorded visit so a crash or a killed tab
// cannot leave a stale timestamp that makes the next visit fetch too much.
export const LAST_VISIT_HEARTBEAT_MS = 60 * 1000
export const LAST_VISIT_KEY = 'earnest.lastVisit'

export function lastVisitSince(stored: string | null | undefined, now: Date = new Date()): string {
  const parsed = typeof stored === 'string' ? Date.parse(stored) : Number.NaN
  // A future value is a clock error or corruption, not a visit to keep;
  // treating it as "since now" would hide everything since the last visit.
  const time = Number.isNaN(parsed) || parsed > now.getTime() ? now.getTime() - LAST_VISIT_FALLBACK_MS : parsed
  return new Date(time).toISOString()
}

// Record the newest visit only. Another tab may have written a newer time,
// and a suspended tab waking after a clock change must not move it backwards.
export function recordVisit(now: Date = new Date()): void {
  try {
    const stored = localStorage.getItem(LAST_VISIT_KEY)
    const parsed = stored ? Date.parse(stored) : Number.NaN
    if (!Number.isNaN(parsed) && parsed >= now.getTime()) return
    localStorage.setItem(LAST_VISIT_KEY, now.toISOString())
  } catch { /* Storage can be disabled; reading the last visit still works. */ }
}
