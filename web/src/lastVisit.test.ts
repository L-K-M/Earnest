import {describe, expect, it} from 'vitest'
import {LAST_VISIT_FALLBACK_MS, lastVisitSince} from './lastVisit'

describe('lastVisitSince', () => {
  const now = new Date('2026-12-01T12:00:00Z')

  it('falls back to a day ago when no visit was recorded', () => {
    expect(lastVisitSince(null, now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
    expect(lastVisitSince(undefined, now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
    expect(lastVisitSince('not a date', now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
  })

  it('keeps a recorded visit, recent or old', () => {
    expect(lastVisitSince('2026-11-30T12:00:00Z', now)).toBe('2026-11-30T12:00:00.000Z')
    expect(lastVisitSince('2026-01-01T00:00:00Z', now)).toBe('2026-01-01T00:00:00.000Z')
  })
})
