// @vitest-environment jsdom
import {afterEach, describe, expect, it} from 'vitest'
import {cleanup, fireEvent, render, screen} from '@testing-library/react'
import type {Entry} from './reader'
import type {FrontStory} from './front'
import {colophonLines, setColophonShown} from './colophon'
import {Colophon} from './Colophon'

function entry(id: number, feedID: number, overrides: Partial<Entry> = {}): Entry {
  return {id, title: `Story ${id}`, url: `https://example.test/${id}`, subscription_id: feedID, feed_id: feedID, deleted: false, state: {}, ...overrides} as Entry
}
function story(id: string, coverage: {feedID: number; source: string; deleted?: boolean}[]): FrontStory {
  const first = coverage[0]
  const representative = entry(Number(id.replace(/\D/g, '')) || 1, first.feedID, {deleted: first.deleted})
  return {
    id,
    entry: representative,
    source_title: first.source,
    published_at: '2026-11-12T09:00:00Z',
    feed_count: new Set(coverage.map(item => item.feedID)).size,
    excerpt: '',
    coverage: coverage.map((item, index) => ({entry: entry(index + 1, item.feedID, {deleted: item.deleted}), source_title: item.source})),
  }
}

afterEach(() => {cleanup(); localStorage.clear()})

describe('colophonLines', () => {
  it('says nothing about an empty edition', () => {
    expect(colophonLines([], 'daily')).toEqual([])
  })

  it('counts stories and distinct feeds over the daily window', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'Harbour Notes'}]),
      story('entry:2', [{feedID: 2, source: 'Night Ferry'}, {feedID: 3, source: 'Bread Diary'}]),
    ], 'daily')
    expect(lines[0]).toBe('2 stories from 3 feeds over the past 24 hours.')
  })

  it('uses the weekly window and singular forms', () => {
    const lines = colophonLines([story('entry:1', [{feedID: 1, source: 'Harbour Notes'}])], 'weekly')
    expect(lines[0]).toBe('1 story from 1 feed over the past 7 days.')
    expect(lines).toHaveLength(1)
  })

  it('counts a story covered by one feed twice as one feed', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'Harbour Notes'}, {feedID: 1, source: 'Harbour Notes'}]),
    ], 'daily')
    expect(lines[0]).toBe('1 story from 1 feed over the past 24 hours.')
    expect(lines.some(line => line.includes('more than one feed'))).toBe(false)
  })

  it('notes stories that appear in more than one feed', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'A'}, {feedID: 2, source: 'B'}]),
      story('entry:2', [{feedID: 3, source: 'C'}]),
    ], 'daily')
    expect(lines).toContain('1 story appears in more than one feed.')
  })

  it('ignores deleted coverage when counting', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'A'}, {feedID: 2, source: 'B', deleted: true}]),
    ], 'daily')
    expect(lines[0]).toBe('1 story from 1 feed over the past 24 hours.')
    expect(lines.some(line => line.includes('more than one feed'))).toBe(false)
  })

  it('names a unique most-covered source with at least two stories', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'Harbour Notes'}]),
      story('entry:2', [{feedID: 1, source: 'Harbour Notes'}, {feedID: 2, source: 'Night Ferry'}]),
      story('entry:3', [{feedID: 3, source: 'Bread Diary'}]),
    ], 'daily')
    expect(lines).toContain('Most coverage: Harbour Notes (2 stories).')
  })

  it('names two tied leaders and stays silent about three or more', () => {
    const tied = colophonLines([
      story('entry:1', [{feedID: 1, source: 'A'}]),
      story('entry:2', [{feedID: 2, source: 'B'}]),
      story('entry:3', [{feedID: 1, source: 'A'}, {feedID: 2, source: 'B'}]),
    ], 'daily')
    expect(tied).toContain('Most coverage: A and B (2 stories each).')
    const three = colophonLines([
      story('entry:1', [{feedID: 1, source: 'A'}, {feedID: 2, source: 'B'}, {feedID: 3, source: 'C'}]),
      story('entry:2', [{feedID: 1, source: 'A'}, {feedID: 2, source: 'B'}, {feedID: 3, source: 'C'}]),
    ], 'daily')
    expect(three.some(line => line.startsWith('Most coverage'))).toBe(false)
  })

  it('stays silent when every source has a single story', () => {
    const lines = colophonLines([
      story('entry:1', [{feedID: 1, source: 'A'}]),
      story('entry:2', [{feedID: 2, source: 'B'}]),
    ], 'daily')
    expect(lines.some(line => line.startsWith('Most coverage'))).toBe(false)
  })
})

describe('Colophon', () => {
  const stories = [
    story('entry:1', [{feedID: 1, source: 'Harbour Notes'}]),
    story('entry:2', [{feedID: 1, source: 'Harbour Notes'}, {feedID: 2, source: 'Night Ferry'}]),
  ]

  it('renders the heading, the lines and its own switch', () => {
    render(<Colophon stories={stories} period="daily" />)
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
    expect(screen.getByText('2 stories from 2 feeds over the past 24 hours.')).toBeTruthy()
    expect(screen.getByText('1 story appears in more than one feed.')).toBeTruthy()
    expect(screen.getByText('Most coverage: Harbour Notes (2 stories).')).toBeTruthy()
    expect(screen.getByRole('button', {name: 'Hide this colophon'})).toBeTruthy()
  })

  it('renders nothing when the edition is empty', () => {
    const {container} = render(<Colophon stories={[]} period="daily" />)
    expect(container.firstChild).toBeNull()
  })

  it('hides itself and remembers the choice in this browser', () => {
    const first = render(<Colophon stories={stories} period="daily" />)
    fireEvent.click(screen.getByRole('button', {name: 'Hide this colophon'}))
    expect(first.container.firstChild).toBeNull()
    expect(localStorage.getItem('earnest.colophon')).toBe('hidden')
    cleanup()
    const second = render(<Colophon stories={stories} period="daily" />)
    expect(second.container.firstChild).toBeNull()
  })

  it('comes back when the choice is reset', () => {
    setColophonShown(false)
    cleanup()
    setColophonShown(true)
    render(<Colophon stories={stories} period="daily" />)
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
    expect(localStorage.getItem('earnest.colophon')).toBeNull()
  })
})
