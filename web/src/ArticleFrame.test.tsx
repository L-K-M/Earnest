// @vitest-environment jsdom
import {afterEach, describe, expect, it, vi} from 'vitest'
import {act, cleanup, fireEvent, render} from '@testing-library/react'
import {ArticleFrame, frameMessage, scrollMove} from './ArticleFrame'
import {loadPlace, savePlace} from './readingPlace'

afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.clear(); vi.useRealTimers() })

describe('scrollMove', () => {
  it('pages like the browser and steps by lines', () => {
    expect(scrollMove(' ', false, 800)).toEqual({by: 700})
    expect(scrollMove(' ', true, 800)).toEqual({by: -700})
    expect(scrollMove('PageDown', false, 800)).toEqual({by: 700})
    expect(scrollMove('PageUp', false, 800)).toEqual({by: -700})
    expect(scrollMove('ArrowDown', false, 800)).toEqual({by: 40})
    expect(scrollMove('ArrowUp', false, 800)).toEqual({by: -40})
    expect(scrollMove('Home', false, 800)).toEqual({to: 'top'})
    expect(scrollMove('End', false, 800)).toEqual({to: 'bottom'})
    expect(scrollMove('j', false, 800)).toBeNull()
  })
  it('still moves in a tiny pane', () => {
    expect(scrollMove(' ', false, 10)).toEqual({by: 40})
  })
})

describe('frameMessage', () => {
  it('accepts heights and keys carrying the load nonce, clamping the height', () => {
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 1234.2}, 'n')).toEqual({earnest: 'height', height: 1235})
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 5e9}, 'n')).toEqual({earnest: 'height', height: 1_000_000})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: 'j', shift: false}, 'n')).toEqual({earnest: 'key', key: 'j', shift: false, repeat: false})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: ' ', shift: 'yes'}, 'n')).toEqual({earnest: 'key', key: ' ', shift: false, repeat: false})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: 'Escape', shift: false}, 'n')).toEqual({earnest: 'key', key: 'Escape', shift: false, repeat: false})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: 'PageDown', shift: false}, 'n')).toEqual({earnest: 'key', key: 'PageDown', shift: false, repeat: false})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: ' ', shift: false, repeat: true}, 'n')).toEqual({earnest: 'key', key: ' ', shift: false, repeat: true})
    expect(frameMessage({nonce: 'n', earnest: 'key', key: ' ', shift: false, repeat: 'yes'}, 'n')).toEqual({earnest: 'key', key: ' ', shift: false, repeat: false})
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 900, shift: 24}, 'n')).toEqual({earnest: 'height', height: 900, shift: 24})
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 900, shift: 0}, 'n')).toEqual({earnest: 'height', height: 900})
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 900, shift: 2_000_000}, 'n')).toEqual({earnest: 'height', height: 900})
    const anchor = {kind: 'text', path: [1, 2], offset: 8, bias: -3}
    expect(frameMessage({nonce: 'n', earnest: 'anchor', id: 4, anchor}, 'n')).toEqual({earnest: 'anchor', id: 4, anchor})
    expect(frameMessage({nonce: 'n', earnest: 'anchor', id: 4, anchor: null}, 'n')).toEqual({earnest: 'anchor', id: 4, anchor: null})
    expect(frameMessage({nonce: 'n', earnest: 'restored', id: 4, y: 620}, 'n')).toEqual({earnest: 'restored', id: 4, y: 620})
    expect(frameMessage({nonce: 'n', earnest: 'restored', id: 4, y: null}, 'n')).toEqual({earnest: 'restored', id: 4, y: null})
  })
  it('ignores anything else', () => {
    for (const data of [null, 'height', 4, {earnest: 'height', height: -1}, {earnest: 'height', height: Number.NaN}, {earnest: 'height'}, {earnest: 'other'}, {nonce: 'n', earnest: 'key', key: ''}, {nonce: 'n', earnest: 'key', key: 'x'.repeat(17)}, {nonce: 'n', earnest: 'key', key: 'Enter'}, {nonce: 'n', earnest: 'key', key: 'F5'}, {nonce: 'n', earnest: 'anchor', id: -1, anchor: null}, {nonce: 'n', earnest: 'anchor', id: 2, anchor: {kind: 'text', path: [], offset: 0, bias: 0}}, {nonce: 'n', earnest: 'restored', id: 2, y: Infinity}, {nonce: 'n', earnest: 'restored', id: 2, y: 'high'}]) {
      expect(frameMessage(data, 'n')).toBeNull()
    }
  })
  it('ignores messages that do not carry this load nonce', () => {
    expect(frameMessage({nonce: 'other', earnest: 'height', height: 2400}, 'n')).toBeNull()
    expect(frameMessage({earnest: 'height', height: 2400}, 'n')).toBeNull()
    expect(frameMessage({nonce: 'n', earnest: 'height', height: 2400}, '')).toBeNull()
  })
})

function mount(src = 'https://content.test/content/1') {
  const view = render(<div className="reader-scroll"><ArticleFrame src={src} /></div>)
  const pane = view.container.querySelector<HTMLDivElement>('.reader-scroll')!
  const frame = view.container.querySelector('iframe')!
  const nonce = new URL(frame.src).searchParams.get('frame_nonce')!
  return {view, pane, frame, nonce}
}
function post(source: MessageEventSource | null, data: unknown) {
  act(() => { window.dispatchEvent(new MessageEvent('message', {data, source})) })
}

describe('ArticleFrame', () => {
  it('hides the blank canvas until the requested article has rendered', () => {
    const {view, frame, nonce} = mount()
    expect(frame.style.visibility).toBe('hidden')
    post(frame.contentWindow, {nonce: 'stale', earnest: 'height', height: 400})
    expect(frame.style.visibility).toBe('hidden')
    post(frame.contentWindow, {nonce, earnest: 'height', height: 400})
    expect(frame.style.visibility).toBe('visible')
    view.rerender(<div className="reader-scroll"><ArticleFrame src="https://content.test/content/2" /></div>)
    const next = view.container.querySelector('iframe')!
    expect(next.style.visibility).toBe('hidden')
    fireEvent.load(frame)
    expect(next.style.visibility).toBe('hidden')
    fireEvent.load(next)
    expect(next.style.visibility).toBe('visible')
  })

  it('runs the article page script in an opaque-origin sandbox', () => {
    const {frame, nonce} = mount()
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts allow-popups allow-popups-to-escape-sandbox')
    expect(frame.title).toBe('Article body')
    expect(nonce).toBeTruthy()
    expect(frame.src).toContain(`frame_nonce=${encodeURIComponent(nonce)}`)
  })

  it('sizes itself to the height its own page reports', () => {
    const {frame, nonce} = mount()
    expect(frame.style.height).toBe('')
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    expect(frame.style.height).toBe('2400px')
  })

  it('ignores messages from any other window', () => {
    const {frame, nonce} = mount()
    post(window, {nonce, earnest: 'height', height: 2400})
    post(null, {nonce, earnest: 'height', height: 2400})
    expect(frame.style.height).toBe('')
  })

  it('ignores messages that do not carry this load nonce', () => {
    const {frame} = mount()
    post(frame.contentWindow, {nonce: 'stale', earnest: 'height', height: 2400})
    post(frame.contentWindow, {earnest: 'height', height: 2400})
    expect(frame.style.height).toBe('')
  })

  it('starts every load unsized, even back to an article it sized before', () => {
    const {view, frame, nonce} = mount()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    expect(frame.style.height).toBe('2400px')
    view.rerender(<div className="reader-scroll"><ArticleFrame src="https://content.test/content/2" /></div>)
    view.rerender(<div className="reader-scroll"><ArticleFrame src="https://content.test/content/1" /></div>)
    const again = view.container.querySelector('iframe')!
    expect(again.style.height).toBe('')
    const fresh = new URL(again.src).searchParams.get('frame_nonce')!
    post(again.contentWindow, {nonce: fresh, earnest: 'height', height: 900})
    expect(again.style.height).toBe('900px')
  })

  it('places the token in the query even for a relative source', () => {
    const {frame, nonce} = mount('/article/1#section')
    const resolved = new URL(frame.src, window.location.href)
    expect(resolved.searchParams.get('frame_nonce')).toBe(nonce)
    expect(resolved.hash).toBe('#section')
  })

  it('renders without randomUUID, for browsers that lack it', () => {
    const original = crypto.randomUUID
    Object.defineProperty(crypto, 'randomUUID', {value: undefined, configurable: true})
    try {
      const {frame, nonce} = mount()
      // 16 random bytes: the token is the message auth.
      expect(nonce).toMatch(/^[0-9a-f]{32}$/)
      expect(frame.src).toContain(`frame_nonce=${encodeURIComponent(nonce)}`)
    } finally {
      Object.defineProperty(crypto, 'randomUUID', {value: original, configurable: true})
    }
  })

  it('starts the next article unsized and drops the previous nonce', () => {
    const {view, frame, nonce} = mount()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    expect(frame.style.height).toBe('2400px')
    view.rerender(<div className="reader-scroll"><ArticleFrame src="https://content.test/content/2" /></div>)
    const next = view.container.querySelector('iframe')!
    expect(next.style.height).toBe('')
    const second = new URL(next.src).searchParams.get('frame_nonce')!
    expect(second).not.toBe(nonce)
    post(next.contentWindow, {nonce, earnest: 'height', height: 2400})
    expect(next.style.height).toBe('')
    post(next.contentWindow, {nonce: second, earnest: 'height', height: 900})
    expect(next.style.height).toBe('900px')
  })

  it('scrolls the reading pane for scrolling keys pressed in the article', () => {
    const {frame, pane, nonce} = mount()
    Object.defineProperty(pane, 'clientHeight', {value: 800})
    Object.defineProperty(pane, 'scrollHeight', {value: 5000})
    const scrollBy = vi.fn()
    const scrollTo = vi.fn()
    pane.scrollBy = scrollBy as typeof pane.scrollBy
    pane.scrollTo = scrollTo as typeof pane.scrollTo
    const keys = vi.fn()
    window.addEventListener('keydown', keys)
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: false})
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: true})
    post(frame.contentWindow, {nonce, earnest: 'key', key: 'End', shift: false})
    window.removeEventListener('keydown', keys)
    expect(scrollBy.mock.calls).toEqual([[{top: 700}], [{top: -700}]])
    expect(scrollTo).toHaveBeenCalledWith({top: 5000})
    expect(keys).not.toHaveBeenCalled()
  })

  it('passes a Space that cannot scroll further down to the app, and scrolls the rest', () => {
    const {frame, pane, nonce} = mount()
    Object.defineProperty(pane, 'clientHeight', {value: 800, configurable: true})
    Object.defineProperty(pane, 'scrollHeight', {value: 5000, configurable: true})
    let top = 4200
    Object.defineProperty(pane, 'scrollTop', {get: () => top, configurable: true})
    const scrollBy = vi.fn()
    pane.scrollBy = scrollBy as typeof pane.scrollBy
    const keys = vi.fn()
    window.addEventListener('keydown', keys)
    // At the end (4200 + 800 >= 5000 - 2): Space goes to the app's shortcuts.
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: false})
    expect(scrollBy).not.toHaveBeenCalled()
    expect(keys).toHaveBeenCalledTimes(1)
    expect(keys.mock.calls[0][0].key).toBe(' ')
    // Page Down at the end still scrolls (a no-op) instead of reaching the app.
    post(frame.contentWindow, {nonce, earnest: 'key', key: 'PageDown', shift: false})
    expect(scrollBy).toHaveBeenCalledWith({top: 700})
    expect(keys).toHaveBeenCalledTimes(1)
    // Shift+Space scrolls back up, away from the end.
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: true})
    expect(scrollBy).toHaveBeenCalledWith({top: -700})
    // Before the end, Space scrolls like any other key.
    top = 1000
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: false})
    expect(scrollBy).toHaveBeenCalledWith({top: 700})
    expect(keys).toHaveBeenCalledTimes(1)
    window.removeEventListener('keydown', keys)
  })

  it('hands other keys to the app as if pressed beside the frame', () => {
    const {frame, nonce} = mount()
    const keys = vi.fn((event: KeyboardEvent) => [event.key, event.shiftKey, event.target])
    window.addEventListener('keydown', keys)
    post(frame.contentWindow, {nonce, earnest: 'key', key: 'j', shift: false})
    post(frame.contentWindow, {nonce, earnest: 'key', key: 'Escape', shift: false})
    window.removeEventListener('keydown', keys)
    expect(keys.mock.results.map(result => result.value)).toEqual([['j', false, frame], ['Escape', false, frame]])
  })

  it('forwards whether a key is held, so a held key does not repeat shortcuts', () => {
    const {frame, nonce} = mount()
    const keys = vi.fn((event: KeyboardEvent) => event.repeat)
    window.addEventListener('keydown', keys)
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: false, repeat: true})
    post(frame.contentWindow, {nonce, earnest: 'key', key: ' ', shift: false})
    post(frame.contentWindow, {nonce, earnest: 'key', key: 'n', shift: false, repeat: true})
    window.removeEventListener('keydown', keys)
    expect(keys.mock.results.map(result => result.value)).toEqual([true, false, true])
  })
})

function mountPlaced() {
  const view = render(<div className="reader-scroll"><ArticleFrame src="https://content.test/content/1" entryID={42} userID={7} /></div>)
  const pane = view.container.querySelector<HTMLDivElement>('.reader-scroll')!
  const frame = view.container.querySelector('iframe')!
  const nonce = new URL(frame.src).searchParams.get('frame_nonce')!
  let top = 0
  Object.defineProperty(pane, 'scrollTop', {get: () => top, set: value => { top = value }, configurable: true})
  Object.defineProperty(pane, 'clientHeight', {value: 400, configurable: true})
  Object.defineProperty(pane, 'scrollHeight', {value: 5000, configurable: true})
  const posts: {id?: number; earnest?: string; [key: string]: unknown}[] = []
  Object.defineProperty(frame.contentWindow, 'postMessage', {value: (data: {earnest?: string}) => { posts.push(data) }, configurable: true, writable: true})
  return {view, pane, frame, nonce, posts}
}

describe('reading place', () => {
  it('restores a saved anchor in a fresh frame after it reports its height', () => {
    const anchor = {kind: 'text' as const, path: [2, 1], offset: 5, bias: 4}
    savePlace(7, 42, 500, anchor)
    const {pane, frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    const restore = posts.find(item => item.earnest === 'restore')
    expect(restore).toMatchObject({earnest: 'restore', anchor})
    expect('nonce' in restore!).toBe(false)
    post(frame.contentWindow, {nonce, earnest: 'restored', id: restore!.id, y: 860})
    expect(pane.scrollTop).toBe(860)
    expect(posts.some(item => item.earnest === 'view')).toBe(true)
  })

  it('sends commands to the frame without the load nonce', () => {
    vi.useFakeTimers()
    savePlace(7, 42, 500, {kind: 'text', path: [1], offset: 0, bias: 0})
    const {frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    const restore = posts.find(item => item.earnest === 'restore')
    post(frame.contentWindow, {nonce, earnest: 'restored', id: restore!.id, y: 500})
    act(() => { vi.advanceTimersByTime(130) })
    const kinds = posts.map(item => item.earnest)
    expect(kinds).toContain('view')
    expect(kinds).toContain('anchor')
    expect(posts.every(item => !('nonce' in item))).toBe(true)
  })

  it('falls back to the saved pixel top when the frame cannot resolve the anchor', () => {
    savePlace(7, 42, 500, {kind: 'text', path: [1], offset: 2, bias: 0})
    const {pane, frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    const restore = posts.find(item => item.earnest === 'restore')
    post(frame.contentWindow, {nonce, earnest: 'restored', id: restore!.id, y: null})
    expect(pane.scrollTop).toBe(500)
  })

  it('restores a place that has no anchor without asking the frame', () => {
    savePlace(7, 42, 320, null)
    const {pane, frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    expect(posts.some(item => item.earnest === 'restore')).toBe(false)
    expect(pane.scrollTop).toBe(320)
  })

  it('applies the shift the frame reports with a new height', () => {
    const {pane, frame, nonce} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    pane.scrollTop = 100
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2600, shift: 150})
    expect(pane.scrollTop).toBe(250)
  })

  it('stores the anchor after scrolling rests', () => {
    vi.useFakeTimers()
    const {pane, frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    pane.scrollTop = 700
    act(() => { pane.dispatchEvent(new Event('scroll')) })
    act(() => { vi.advanceTimersByTime(130) })
    const request = posts.filter(item => item.earnest === 'anchor').at(-1)
    expect(request).toBeTruthy()
    const anchor = {kind: 'text' as const, path: [3, 0], offset: 12, bias: 6}
    post(frame.contentWindow, {nonce, earnest: 'anchor', id: request!.id, anchor})
    expect(loadPlace(7, 42)).toMatchObject({top: 700, anchor})
  })

  it('keeps the pixel top when the article closes before the anchor arrives', () => {
    const {view, pane, frame, nonce, posts} = mountPlaced()
    post(frame.contentWindow, {nonce, earnest: 'height', height: 2400})
    const request = posts.find(item => item.earnest === 'anchor')
    if (request) post(frame.contentWindow, {nonce, earnest: 'anchor', id: request.id, anchor: {kind: 'text', path: [1], offset: 1, bias: 0}})
    pane.scrollTop = 640
    act(() => { pane.dispatchEvent(new Event('scroll')) })
    view.unmount()
    expect(loadPlace(7, 42)).toMatchObject({top: 640, anchor: null})
  })
})
