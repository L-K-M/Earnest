import {describe, expect, it} from 'vitest'
import {keptCandidates, keptDateLabel, pickKept, type KeptCandidate} from './keptPick'

const register = (value: string, occurredAt: number) => ({value, rev: 1n, occurredAt, actor: 1n, source: ''}) as never
const stateOf = (keptValue: string, keptAt: number, seenAt: number) => ({
  kept: register(keptValue, keptAt),
  seen: register('seen', seenAt),
}) as never

describe('keptCandidates', () => {
  const entries = [
    {id: 1n, deleted: false},
    {id: 2n, deleted: false},
    {id: 3n, deleted: true},
    {id: 4n, deleted: false},
  ]

  it('reads kept articles from the local copy and skips deleted ones', () => {
    const states = new Map<bigint, never>([
      [1n, stateOf('true', 1000, 500)],
      [2n, stateOf('false', 0, 0)],
      [3n, stateOf('true', 1000, 500)],
      [4n, stateOf('true', 2000, 3000)],
    ])
    const out = keptCandidates(entries, id => states.get(id) ?? stateOf('false', 0, 0))
    expect(out.map(c => c.id)).toEqual([1, 4])
  })

  it('marks opened-since when seen is newer than kept', () => {
    const states = new Map<bigint, never>([
      [1n, stateOf('true', 1000, 500)],
      [4n, stateOf('true', 2000, 3000)],
    ])
    const out = keptCandidates(entries.filter(e => e.id !== 2n && e.id !== 3n), id => states.get(id) ?? stateOf('false', 0, 0))
    expect(out.find(c => c.id === 1)?.openedSince).toBe(false)
    expect(out.find(c => c.id === 4)?.openedSince).toBe(true)
  })

  it('treats an equal timestamp as not opened since', () => {
    const out = keptCandidates([{id: 1n, deleted: false}], () => stateOf('true', 1000, 1000))
    expect(out[0].openedSince).toBe(false)
  })
})

describe('pickKept', () => {
  const candidate = (id: number, keptAt: number, openedSince: boolean): KeptCandidate => ({id, keptAt, openedSince})

  it('returns null when nothing is kept', () => {
    expect(pickKept([], () => 0)).toBeNull()
  })

  it('prefers what was kept long ago and not opened since', () => {
    const candidates = [
      candidate(1, 3000, false),
      candidate(2, 1000, false),
      candidate(3, 2000, true),
    ]
    // Oldest unopened is 2; a random draw of 0 must land on it.
    expect(pickKept(candidates, () => 0)?.id).toBe(2)
  })

  it('never picks an opened-since article while an unopened one exists', () => {
    const candidates = Array.from({length: 40}, (_, i) => candidate(i + 1, 1000 + i, i > 0))
    for (const draw of [0, 0.5, 0.999]) {
      const pick = pickKept(candidates, () => draw)
      expect(pick?.openedSince).toBe(false)
    }
  })

  it('draws only from the 25 longest-kept', () => {
    const candidates = Array.from({length: 100}, (_, i) => candidate(i + 1, 1000 + i, false))
    const pick = pickKept(candidates, () => 0.999999)
    // The pool is the oldest 25 by keptAt; the last draw lands on the 25th.
    expect(pick?.id).toBe(25)
  })

  it('falls back to all kept when every one was opened since', () => {
    const candidates = [candidate(1, 1000, true), candidate(2, 2000, true)]
    expect(pickKept(candidates, () => 0)?.id).toBe(1)
  })
})

describe('keptDateLabel', () => {
  it('is empty when the keep time is unknown', () => {
    expect(keptDateLabel(0)).toBe('')
    expect(keptDateLabel(Number.NaN)).toBe('')
  })

  it('says the day and month in the reader’s locale', () => {
    const label = keptDateLabel(new Date('2026-03-03T12:00:00Z').getTime(), new Date('2026-12-29T12:00:00Z'))
    expect(label).toBe(new Date('2026-03-03T12:00:00Z').toLocaleDateString(undefined, {day: 'numeric', month: 'long'}))
  })

  it('adds the year when the keep was not this year', () => {
    const label = keptDateLabel(new Date('2025-03-03T12:00:00Z').getTime(), new Date('2026-12-29T12:00:00Z'))
    expect(label).toBe(new Date('2025-03-03T12:00:00Z').toLocaleDateString(undefined, {day: 'numeric', month: 'long', year: 'numeric'}))
  })
})
