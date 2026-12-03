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

// Capture the window before the authenticated visit writes its first heartbeat.
export function visitWindow(now: Date = new Date()): {since: string; sessionStart: string} {
  let stored: string | null = null
  try { stored = localStorage.getItem(LAST_VISIT_KEY) } catch { /* Storage can be disabled. */ }
  return {since: lastVisitSince(stored, now), sessionStart: now.toISOString()}
}

export function recordVisit(now: Date = new Date()): void {
  try {
    const stored = Date.parse(localStorage.getItem(LAST_VISIT_KEY) ?? '')
    // A near-future value can be a more recent write from another tab.
    // A larger clock correction must recover without waiting for it.
    if (stored >= now.getTime() && stored - now.getTime() <= LAST_VISIT_HEARTBEAT_MS) return
    localStorage.setItem(LAST_VISIT_KEY, now.toISOString())
  } catch { /* Storage can be disabled. */ }
}
