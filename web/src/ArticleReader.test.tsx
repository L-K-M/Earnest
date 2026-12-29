// @vitest-environment jsdom
import {afterEach, expect, it, vi} from 'vitest'
import {act, cleanup, render, screen, waitFor, within} from '@testing-library/react'
import {QueryClient, QueryClientProvider} from '@tanstack/react-query'
import {Reader, type KeyHint} from './ArticleReader'
import {defaultSettings} from './Settings'
import {request} from './request'
import type {Entry} from './reader'

vi.mock('./request', () => ({request: vi.fn().mockResolvedValue({url: 'https://content.test/content/1'})}))
const online = vi.hoisted(() => ({value: true}))
vi.mock('./offline/Offline', () => ({useOnline: () => online.value, OfflineArticle: () => <div>Offline reading copy</div>}))
vi.mock('./pipeline/Pipeline', () => ({Summary: () => null}))
vi.mock('./search/Search', () => ({MoreLikeThis: () => null}))
afterEach(() => { cleanup(); vi.unstubAllGlobals(); online.value = true })

it('opens the article title in a new tab without giving the publisher an opener', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const heading = screen.getByRole('heading', {name: 'An article'})
  const link = within(heading).getByRole('link', {name: 'An article'})
  expect(link.getAttribute('href')).toBe(entry.url)
  expect(link.getAttribute('target')).toBe('_blank')
  expect(link.getAttribute('rel')).toBe('noopener noreferrer')
})

it('offers no original link when the article carries no publisher URL', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: '', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  expect(screen.queryByRole('link', {name: 'Open original'})).toBeNull()
  const heading = screen.getByRole('heading', {name: 'An article'})
  expect(within(heading).queryByRole('link')).toBeNull()
  expect(within(screen.getByRole('group', {name: 'Article actions'})).getByRole('button', {name: 'Copy link'})).toBeTruthy()
})

it('labels the close and unread shortcuts and shows the shortcut hints it is given', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const reader = (hints?: KeyHint[]) => <QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} hints={hints} />
  </QueryClientProvider>
  const {container, rerender} = render(reader([{keys: ['j', 'k'], label: 'Next or previous'}, {keys: ['?'], label: 'All shortcuts'}]))
  const toolbar = screen.getByRole('group', {name: 'Article actions'})
  const back = within(toolbar).getByRole('button', {name: 'Back'})
  expect(back.getAttribute('aria-keyshortcuts')).toBe('Escape c')
  expect(back.getAttribute('title')).toBe('Back (Esc or c)')
  const unread = within(toolbar).getByRole('button', {name: 'Mark unread'})
  expect(unread.getAttribute('aria-keyshortcuts')).toBe('u m Shift+U')
  expect(unread.getAttribute('title')).toBe('Mark unread (u)')
  // Sit between the article's actions and the links out, hidden from
  // assistive technology, which hears each button's own keys instead.
  const strip = container.querySelector('.tool-hints')!
  expect(strip.getAttribute('aria-hidden')).toBe('true')
  expect(unread.compareDocumentPosition(strip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(strip.compareDocumentPosition(within(toolbar).getByRole('link', {name: 'Open original'})) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect([...strip.querySelectorAll('.tool-hint')].map(hint => [[...hint.querySelectorAll('kbd')].map(key => key.textContent), hint.textContent])).toEqual([[['j', 'k'], 'jkNext or previous'], [['?'], '?All shortcuts']])
  rerender(reader())
  expect(container.querySelector('.tool-hints')!.childElementCount).toBe(0)
})

it('offers a configured integration send in the article toolbar, but not an unconfigured one', async () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const original = vi.mocked(request).getMockImplementation()
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/integrations' && !options?.method) return {
      karakeep: {url: 'https://karakeep.test', default_list_id: '', default_label: '', token_set: true},
      hister: {url: '', default_list_id: '', default_label: '', token_set: false},
    }
    return {url: 'https://content.test/content/1'}
  })
  try {
    const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
    render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
      <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
    </QueryClientProvider>)
    expect(await screen.findByRole('button', {name: 'Send to Karakeep'})).toBeTruthy()
    expect(screen.queryByRole('button', {name: 'Send to Hister'})).toBeNull()
  } finally {
    if (original) vi.mocked(request).mockImplementation(original)
  }
})

it('shows a decorative reading progress edge without hiding the article',() => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const {container} = render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const progress = container.querySelector('.reader-progress')
  expect(progress?.getAttribute('aria-hidden')).toBe('true')
  expect(progress?.previousElementSibling).toBeNull()
  expect(screen.getByRole('heading',{name:'An article'})).toBeTruthy()
})

it('refreshes progress when content size changes without a scroll event',async () => {
  class MockResizeObserver {
    static instances: MockResizeObserver[] = []
    constructor(private readonly callback: () => void) { MockResizeObserver.instances.push(this) }
    observe() {}
    disconnect() {}
    fire() { this.callback() }
  }
  MockResizeObserver.instances = []
  vi.stubGlobal('ResizeObserver', MockResizeObserver)
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const {container} = render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => <div>Body</div>} />
  </QueryClientProvider>)
  const scroller = container.querySelector('.reader-scroll')!
  Object.defineProperty(scroller, 'scrollHeight', {value: 200, configurable: true})
  Object.defineProperty(scroller, 'clientHeight', {value: 100, configurable: true})
  Object.defineProperty(scroller, 'scrollTop', {value: 50, configurable: true})
  await waitFor(() => expect(MockResizeObserver.instances.length).toBeGreaterThan(0))
  await act(async () => { for (const observer of MockResizeObserver.instances) observer.fire() })
  const bar = container.querySelector('.reader-progress span') as HTMLElement
  expect(bar.style.transform).toBe('scaleX(0.5)')
})

it('suppresses a stale content error banner once the browser goes offline',async () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  vi.mocked(request).mockRejectedValue(new Error('Network down'))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  // A fresh element per render (React bails out on an identical reference)
  // around one shared client, so the query keeps its error across renders.
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  const reader = () => <QueryClientProvider client={client}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => <div>Body</div>} />
  </QueryClientProvider>
  const {rerender} = render(reader())
  // Online, the failed content fetch shows its error and a Try again.
  await screen.findByText('Network down')
  expect(screen.getByRole('button',{name:'Try again'})).toBeTruthy()
  // Offline, the disabled query keeps its error, but the banner and its dead
  // Try again must not cover the offline copy.
  online.value = false
  rerender(reader())
  await waitFor(() => expect(screen.queryByText('Network down')).toBeNull())
  expect(screen.queryByRole('button',{name:'Try again'})).toBeNull()
  expect(screen.getByText('Offline reading copy')).toBeTruthy()
})
