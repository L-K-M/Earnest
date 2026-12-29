import {describe, expect, it} from 'vitest'
import {updatedLabel} from './format'

// The refresh line names the day whenever the paper was loaded on another day.
describe('updatedLabel', () => {
  const at = (day: number, hour: number) => new Date(2026, 10, day, hour, 31).toISOString()

  it('carries only the clock time on the same day', () => {
    const label = updatedLabel(at(12, 9), new Date(2026, 10, 12, 23, 55))
    expect(label).toBe(new Date(at(12, 9)).toLocaleTimeString(undefined, {timeStyle: 'short'}))
    expect(label).not.toContain(',')
  })

  it('names the weekday within the week', () => {
    const label = updatedLabel(at(11, 21), new Date(2026, 10, 12, 9, 0))
    expect(label).toContain(new Date(at(11, 21)).toLocaleDateString(undefined, {weekday: 'long'}))
    expect(label).toContain(new Date(at(11, 21)).toLocaleTimeString(undefined, {timeStyle: 'short'}))
  })

  it('names the date after a week', () => {
    const label = updatedLabel(at(5, 21), new Date(2026, 10, 12, 9, 0))
    expect(label).toContain(new Date(at(5, 21)).toLocaleDateString(undefined, {month: 'short', day: 'numeric'}))
    expect(label).not.toContain(new Date(at(5, 21)).toLocaleDateString(undefined, {weekday: 'long'}))
  })

  it('includes the year when it differs', () => {
    const old = new Date(2025, 11, 30, 21, 31).toISOString()
    expect(updatedLabel(old, new Date(2026, 10, 12, 9, 0))).toContain('2025')
  })

  it('flips from clock time to weekday as midnight passes', () => {
    const stored = at(12, 23)
    expect(updatedLabel(stored, new Date(2026, 10, 12, 23, 59))).not.toContain(',')
    expect(updatedLabel(stored, new Date(2026, 10, 13, 0, 1))).toContain(
      new Date(stored).toLocaleDateString(undefined, {weekday: 'long'}),
    )
  })

  it('is empty for a missing or invalid time', () => {
    expect(updatedLabel(undefined)).toBe('')
    expect(updatedLabel('not a date')).toBe('')
  })
})
