// @vitest-environment jsdom
import {afterEach, describe, expect, it, vi} from 'vitest'
import {act, cleanup, fireEvent, render, screen} from '@testing-library/react'
import {colophonLines, setColophonShown, TYPEFACE_NAME} from './colophon'
import {Colophon} from './Colophon'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  localStorage.clear()
  // Reset the in-memory choice to the default (shown) with working storage.
  setColophonShown(true)
})

describe('colophonLines', () => {
  it('names the daily edition and the hour it was set', () => {
    const lines = colophonLines('daily', '2026-12-29T07:12:00Z', 'serif')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toMatch(/^Today’s edition, set at .+ on your own server\.$/)
    expect(lines[1]).toBe('Set in Serif, drawn from your feeds alone.')
  })

  it('names the weekly edition', () => {
    const lines = colophonLines('weekly', '2026-12-29T07:12:00Z', 'serif')
    expect(lines[0]).toMatch(/^This week’s edition, set at .+ on your own server\.$/)
  })

  it('formats the hour in the reader’s locale', () => {
    const lines = colophonLines('daily', '2026-12-29T07:12:00Z', 'serif')
    const expected = new Date('2026-12-29T07:12:00Z').toLocaleTimeString(undefined, {hour: 'numeric', minute: '2-digit'})
    expect(lines[0]).toContain(`set at ${expected} `)
  })

  it('omits the hour when the timestamp is unusable', () => {
    const lines = colophonLines('daily', 'not-a-date', 'serif')
    expect(lines[0]).toBe('Today’s edition, set on your own server.')
  })

  it('names each typeface choice as Settings does', () => {
    expect(TYPEFACE_NAME.serif).toBe('Serif')
    expect(TYPEFACE_NAME.sans).toBe('Sans serif')
    expect(TYPEFACE_NAME.dyslexic).toBe('the dyslexia-friendly face')
    expect(colophonLines('daily', '2026-12-29T07:12:00Z', 'sans')[1]).toBe('Set in Sans serif, drawn from your feeds alone.')
    expect(colophonLines('daily', '2026-12-29T07:12:00Z', 'dyslexic')[1]).toBe('Set in the dyslexia-friendly face, drawn from your feeds alone.')
  })

  it('never counts stories or feeds', () => {
    const lines = colophonLines('daily', '2026-12-29T07:12:00Z', 'serif').join(' ')
    expect(lines).not.toMatch(/\d+ stor/)
    expect(lines).not.toMatch(/\d+ feed/)
  })
})

describe('Colophon', () => {
  const setAt = '2026-12-29T07:12:00Z'

  it('renders the heading, the two lines and its own switch', () => {
    render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
    expect(screen.getByText(/^Today’s edition, set at .+ on your own server\.$/)).toBeTruthy()
    expect(screen.getByText('Set in Serif, drawn from your feeds alone.')).toBeTruthy()
    expect(screen.getByRole('button', {name: 'Hide this colophon'})).toBeTruthy()
  })

  it('renders nothing without an edition time', () => {
    const {container} = render(<Colophon period="daily" setAt="" font="serif" />)
    expect(container.firstChild).toBeNull()
  })

  it('hides itself and remembers the choice in this browser', () => {
    const first = render(<Colophon period="daily" setAt={setAt} font="serif" />)
    fireEvent.click(screen.getByRole('button', {name: 'Hide this colophon'}))
    expect(first.container.firstChild).toBeNull()
    expect(localStorage.getItem('earnest.colophon')).toBe('hidden')
    cleanup()
    const second = render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(second.container.firstChild).toBeNull()
  })

  it('keeps the choice in memory for the visit when storage is blocked', () => {
    // Private mode and denied cookies make every storage access throw; the
    // hide button must still work and the choice must survive a remount.
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => { throw new Error('blocked') })
    const first = render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
    fireEvent.click(screen.getByRole('button', {name: 'Hide this colophon'}))
    expect(first.container.firstChild).toBeNull()
    cleanup()
    const second = render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(second.container.firstChild).toBeNull()
    // Showing again works too, still without storage.
    setColophonShown(true)
    cleanup()
    const third = render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
    expect(third.container.firstChild).not.toBeNull()
  })

  it('lets a storage event from another tab win over the in-memory choice', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    setColophonShown(false)
    render(<Colophon period="daily" setAt={setAt} font="serif" />)
    expect(document.querySelector('.front-colophon')).toBeNull()
    // Another tab chose to show it; storage works again there and here.
    // act flushes the store refresh, which React batches outside its own events.
    vi.restoreAllMocks()
    localStorage.removeItem('earnest.colophon')
    act(() => { window.dispatchEvent(new Event('storage')) })
    expect(screen.getByRole('heading', {name: 'Colophon'})).toBeTruthy()
  })
})
