// @vitest-environment jsdom
import {afterEach, describe, expect, it} from 'vitest'
import {cleanup, render, screen} from '@testing-library/react'
import type {Entry} from './reader'
import {TIDE_MIN_GAP_MS, TideLine, tideBoundary, tideLineEnabled, useTideBoundary} from './TideLine'

const entry = (id: number, firstSeen: string) => ({id, first_seen_at: firstSeen}) as Entry

// A returning reader: the previous visit ended 25 hours before this one
// started. Newest first, as the river orders them.
const SINCE = '2026-12-28T07:00:00Z'
const START = '2026-12-29T08:00:00Z'
const river = [
  entry(1, '2026-12-29T07:30:00Z'),
  entry(2, '2026-12-29T06:00:00Z'),
  entry(3, '2026-12-27T10:00:00Z'),
  entry(4, '2026-12-26T09:00:00Z'),
]

afterEach(cleanup)

describe('tideBoundary', () => {
  it('marks the first entry that was already here at the last visit', () => {
    expect(tideBoundary(river, SINCE, START)).toBe(3)
  })

  it('is quiet when nothing new sits above the boundary', () => {
    expect(tideBoundary([entry(1, '2026-12-27T10:00:00Z'), entry(2, '2026-12-26T09:00:00Z')], SINCE, START)).toBeNull()
  })

  it('is quiet while every loaded entry is new — the boundary may be in a later page', () => {
    expect(tideBoundary(river.slice(0, 2), SINCE, START)).toBeNull()
    expect(tideBoundary([], SINCE, START)).toBeNull()
  })

  it('is quiet for a return within two minutes — a reload, not a visit', () => {
    const reload = new Date(Date.parse(START) - TIDE_MIN_GAP_MS + 1000).toISOString()
    expect(tideBoundary(river, reload, START)).toBeNull()
    expect(tideBoundary(river, START, START)).toBeNull()
  })

  it('shows the line again once the gap passes two minutes', () => {
    const justOver = new Date(Date.parse(START) - TIDE_MIN_GAP_MS - 1000).toISOString()
    // Entries fresh enough to have arrived inside a two-minute window.
    const fresh = [entry(1, '2026-12-29T07:59:30Z'), entry(2, '2026-12-29T07:58:30Z'), entry(3, '2026-12-27T10:00:00Z')]
    expect(tideBoundary(fresh, justOver, START)).toBe(3)
  })

  it('is quiet on a first visit, when no visit is recorded (the one-day fallback)', () => {
    const fallback = new Date(Date.parse(START) - 24 * 60 * 60 * 1000).toISOString()
    expect(tideBoundary(river, fallback, START)).toBeNull()
  })

  it('is quiet when the timestamps cannot be read', () => {
    expect(tideBoundary(river, 'not-a-date', START)).toBeNull()
    expect(tideBoundary(river, SINCE, 'not-a-date')).toBeNull()
  })

  it('counts an unreadable first-seen timestamp as old, never as new', () => {
    const mixed = [entry(1, '2026-12-29T07:30:00Z'), entry(2, ''), entry(3, '2026-12-27T10:00:00Z')]
    expect(tideBoundary(mixed, SINCE, START)).toBe(2)
  })
})

describe('tideLineEnabled', () => {
  it('marks only the flow views, not shelves or the grouped edition', () => {
    for (const kind of ['all', 'today', 'feed', 'folder', 'label']) expect(tideLineEnabled(kind)).toBe(true)
    for (const kind of ['later', 'kept', 'done', 'edition']) expect(tideLineEnabled(kind)).toBe(false)
  })
})

describe('TideLine', () => {
  it('renders one quiet rule with one word', () => {
    render(<TideLine />)
    expect(screen.getByRole('separator', {name: 'Earlier articles'})).toBeTruthy()
    expect(screen.getByText('Earlier')).toBeTruthy()
  })
})

describe('useTideBoundary', () => {
  function Harness({entries, scope = 'a', enabled = true}: {entries: Entry[]; scope?: string; enabled?: boolean}) {
    const id = useTideBoundary(entries, SINCE, START, scope, enabled)
    return <output data-testid="tide">{id === null ? 'none' : String(id)}</output>
  }

  it('freezes the boundary once found, so the line never moves mid-read', () => {
    const view = render(<Harness entries={river} />)
    expect(screen.getByTestId('tide').textContent).toBe('3')
    // A refetch that changes everything above and below must not move it.
    view.rerender(<Harness entries={[entry(9, '2026-12-29T07:59:00Z'), entry(8, '2026-12-29T07:58:00Z')]} />)
    expect(screen.getByTestId('tide').textContent).toBe('3')
  })

  it('finds the boundary when a later page loads it', () => {
    const view = render(<Harness entries={river.slice(0, 2)} />)
    expect(screen.getByTestId('tide').textContent).toBe('none')
    view.rerender(<Harness entries={river} />)
    expect(screen.getByTestId('tide').textContent).toBe('3')
  })

  it('starts a new marker for a new list scope', () => {
    const view = render(<Harness entries={river} />)
    expect(screen.getByTestId('tide').textContent).toBe('3')
    view.rerender(<Harness entries={river.slice(0, 2)} scope="b" />)
    expect(screen.getByTestId('tide').textContent).toBe('none')
    view.rerender(<Harness entries={river} scope="b" />)
    expect(screen.getByTestId('tide').textContent).toBe('3')
  })

  it('renders nothing where no line is honest', () => {
    render(<Harness entries={river} enabled={false} />)
    expect(screen.getByTestId('tide').textContent).toBe('none')
  })
})
