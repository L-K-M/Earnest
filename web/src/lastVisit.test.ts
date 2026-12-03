// @vitest-environment jsdom
import {afterEach, describe, expect, it} from 'vitest'
import {LAST_VISIT_FALLBACK_MS, LAST_VISIT_KEY, lastVisitSince, recordVisit} from './lastVisit'

afterEach(() => localStorage.clear())

describe('lastVisitSince', () => {
  const now = new Date('2026-12-01T12:00:00Z')

  it('falls back to a day ago when no visit was recorded', () => {
    expect(lastVisitSince(null, now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
    expect(lastVisitSince(undefined, now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
    expect(lastVisitSince('not a date', now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
    expect(lastVisitSince('2027-01-01T00:00:00Z', now)).toBe(new Date(now.getTime() - LAST_VISIT_FALLBACK_MS).toISOString())
  })

  it('keeps a recorded visit, recent or old', () => {
    expect(lastVisitSince('2026-11-30T12:00:00Z', now)).toBe('2026-11-30T12:00:00.000Z')
    expect(lastVisitSince('2026-01-01T00:00:00Z', now)).toBe('2026-01-01T00:00:00.000Z')
  })

  describe('recordVisit', () => {
    it('keeps a nearby timestamp written by another tab', () => {
      localStorage.setItem(LAST_VISIT_KEY, '2026-12-01T12:00:01.000Z')
      recordVisit(now)
      expect(localStorage.getItem(LAST_VISIT_KEY)).toBe('2026-12-01T12:00:01.000Z')
    })

    it('repairs a future timestamp so the next visit has a usable starting point', () => {
      localStorage.setItem(LAST_VISIT_KEY, '2026-12-01T13:00:00Z')
      recordVisit(new Date('2026-12-01T12:00:00Z'))
      expect(localStorage.getItem(LAST_VISIT_KEY)).toBe('2026-12-01T12:00:00.000Z')
      recordVisit(new Date('2026-12-01T14:00:00Z'))
      expect(localStorage.getItem(LAST_VISIT_KEY)).toBe('2026-12-01T14:00:00.000Z')
    })
  })
})
