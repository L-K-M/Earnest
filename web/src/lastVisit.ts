// Today's "While you were out" asks the server for agent changes since the
// last visit. A first visit has no stored time, and treating that as the
// epoch would page through an agent's whole history. Until a visit is
// recorded, look back one day, matching the native clients' window.
export const LAST_VISIT_FALLBACK_MS = 24 * 60 * 60 * 1000
// A long-lived tab refreshes the recorded visit so a crash or a killed tab
// cannot leave a stale timestamp that makes the next visit fetch too much.
export const LAST_VISIT_HEARTBEAT_MS = 60 * 1000

export function lastVisitSince(stored: string | null | undefined, now: Date = new Date()): string {
  const parsed = typeof stored === 'string' ? Date.parse(stored) : Number.NaN
  const time = Number.isNaN(parsed) ? now.getTime() - LAST_VISIT_FALLBACK_MS : parsed
  return new Date(time).toISOString()
}
