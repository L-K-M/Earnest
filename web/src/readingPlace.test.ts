// @vitest-environment jsdom
import {afterEach, describe, expect, it, vi} from 'vitest'
import {clearReadingPlaces, loadPlace, normalizeAnchor, savePlace} from './readingPlace'

afterEach(() => { localStorage.clear(); vi.useRealTimers(); vi.restoreAllMocks() })

describe('readingPlace', () => {
  it('round-trips a place with its text anchor', () => {
    const anchor = {kind: 'text' as const, path: [3, 1, 0], offset: 42, bias: 7}
    savePlace(7, 99, 1234.6, anchor)
    expect(loadPlace(7, 99)).toMatchObject({top: 1235, anchor})
  })

  it('keeps the pixel top when the stored anchor is broken', () => {
    localStorage.setItem('earnest.place.7.99', JSON.stringify({top: 12, anchor: {kind: 'text', path: [], offset: 1, bias: 0}, at: 1}))
    expect(loadPlace(7, 99)).toEqual({top: 12, anchor: null, at: 1})
  })

  it('rejects invalid places and never reads another account', () => {
    localStorage.setItem('earnest.place.7.99', JSON.stringify({top: -5, anchor: null, at: 1}))
    expect(loadPlace(7, 99)).toBeUndefined()
    localStorage.setItem('earnest.place.7.99', 'not json')
    expect(loadPlace(7, 99)).toBeUndefined()
    savePlace(7, 99, 20, null)
    expect(loadPlace(8, 99)).toBeUndefined()
    expect(loadPlace(0, 99)).toBeUndefined()
  })

  it('bounds anchors read from storage', () => {
    expect(normalizeAnchor(null)).toBeNull()
    expect(normalizeAnchor({kind: 'other', path: [1], offset: 0, bias: 0})).toBeNull()
    expect(normalizeAnchor({kind: 'text', path: [], offset: 0, bias: 0})).toBeNull()
    expect(normalizeAnchor({kind: 'text', path: [1, -1], offset: 0, bias: 0})).toBeNull()
    expect(normalizeAnchor({kind: 'text', path: [1], offset: 1.5, bias: 0})).toBeNull()
    expect(normalizeAnchor({kind: 'text', path: [1], offset: 0, bias: 2_000_000})).toBeNull()
    expect(normalizeAnchor({kind: 'element', path: [1], offset: 99, bias: 2})).toEqual({kind: 'element', path: [1], offset: 0, bias: 2})
  })

  it('keeps the newest 100 places per account', () => {
    let now = 1000
    vi.spyOn(Date, 'now').mockImplementation(() => ++now)
    for (let entry = 1; entry <= 105; entry += 1) savePlace(7, entry, entry, null)
    expect(loadPlace(7, 1)).toBeUndefined()
    expect(loadPlace(7, 5)).toBeUndefined()
    expect(loadPlace(7, 6)?.top).toBe(6)
    expect(loadPlace(7, 105)?.top).toBe(105)
    savePlace(8, 1, 1, null)
    expect(loadPlace(8, 1)?.top).toBe(1)
  })

  it('clears every account place on sign out', () => {
    savePlace(7, 1, 10, null)
    savePlace(8, 1, 20, null)
    localStorage.setItem('earnest.front.7.daily', '{}')
    clearReadingPlaces()
    expect(loadPlace(7, 1)).toBeUndefined()
    expect(loadPlace(8, 1)).toBeUndefined()
    expect(localStorage.getItem('earnest.front.7.daily')).toBe('{}')
  })

  it('stays quiet when storage refuses a write', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('full') })
    expect(() => savePlace(7, 1, 10, null)).not.toThrow()
  })
})
