// @vitest-environment jsdom
import {afterEach, expect, it, vi} from 'vitest'
import {act, cleanup, fireEvent, render, screen, waitFor, within} from '@testing-library/react'
import {QueryClient, QueryClientProvider} from '@tanstack/react-query'
import {Reader, type KeyHint} from './ArticleReader'
import {defaultSettings, type ReadingSettings} from './Settings'
import {request} from './request'
import type {Entry} from './reader'

vi.mock('./request', () => ({request: vi.fn().mockResolvedValue({url: 'https://content.test/content/1'})}))
const net = vi.hoisted(() => ({online: true}))
vi.mock('./offline/Offline', () => ({useOnline: () => net.online, OfflineArticle: () => <div>Saved text</div>}))
vi.mock('./pipeline/Pipeline', () => ({Summary: () => null}))
vi.mock('./search/Search', () => ({MoreLikeThis: () => null}))
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  net.online = true
  vi.mocked(request).mockReset()
  vi.mocked(request).mockResolvedValue({url: 'https://content.test/content/1'})
})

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

it('copies and shares the reader address when the article carries no publisher URL', () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  const share = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('navigator', {clipboard: {writeText}, share})
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: '', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  expect(screen.queryByRole('link', {name: 'Open original'})).toBeNull()
  const heading = screen.getByRole('heading', {name: 'An article'})
  expect(within(heading).queryByRole('link')).toBeNull()
  const toolbar = within(screen.getByRole('group', {name: 'Article actions'}))
  fireEvent.click(toolbar.getByRole('button', {name: 'Copy link'}))
  expect(writeText).toHaveBeenCalledWith(window.location.href)
  fireEvent.click(toolbar.getByRole('button', {name: 'Share'}))
  expect(share).toHaveBeenCalledWith({title: entry.title, url: window.location.href})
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


it('plays safe audio and video enclosures inline without preloading them', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An episode', url: 'https://publisher.test/episode', enclosures: [
    {url: 'https://media.example.test/episode.mp3', type: 'audio/mpeg; charset=binary', length: 1234567},
    {url: 'https://media.example.test/watch/', type: 'video/mp4'},
    {url: 'javascript:alert(1)', type: 'audio/mpeg'},
    {url: 'https://user:secret@media.example.test/private.mp3', type: 'audio/mpeg'},
  ], state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const {container} = render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const attachments = screen.getByRole('region', {name: 'Attachments'})
  expect(container.querySelector('audio[src],video[src]')).toBeNull()
  fireEvent.click(within(attachments).getByRole('button', {name: 'Play episode.mp3'}))
  expect(container.querySelector('video[src]')).toBeNull()
  fireEvent.click(within(attachments).getByRole('button', {name: 'Play video attachment'}))
  const audio = container.querySelectorAll('audio')
  const video = container.querySelectorAll('video')
  expect(audio).toHaveLength(1)
  expect(audio[0].getAttribute('src')).toBe('https://media.example.test/episode.mp3')
  expect(audio[0].getAttribute('preload')).toBe('none')
  expect(video).toHaveLength(1)
  expect(video[0].getAttribute('src')).toBe('https://media.example.test/watch/')
  expect(video[0].getAttribute('preload')).toBe('none')
  expect(within(attachments).getByRole('link', {name: 'Open episode.mp3'}).getAttribute('href')).toBe('https://media.example.test/episode.mp3')
  expect(within(attachments).getByRole('link', {name: 'Open video attachment'}).getAttribute('href')).toBe('https://media.example.test/watch/')
  expect(attachments.textContent).toContain('1.2 MB')
  expect(attachments.textContent).not.toContain('private.mp3')
  expect(container.querySelector('script')).toBeNull()
})

it('uses decoded file names to tell same-kind attachments apart', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An episode', url: 'https://publisher.test/episode', enclosures: [
    {url: 'https://media.example.test/shows/first%20episode.mp3', type: 'audio/mpeg'},
    {url: 'https://media.example.test/shows/second-episode.mp3', type: 'audio/mpeg'},
  ], state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const attachments = screen.getByRole('region', {name: 'Attachments'})
  expect(screen.getByLabelText('Play first episode.mp3')).toBeTruthy()
  expect(screen.getByLabelText('Play second-episode.mp3')).toBeTruthy()
  expect(within(attachments).getByRole('link', {name: 'Open first episode.mp3'})).toBeTruthy()
  expect(within(attachments).getByRole('link', {name: 'Open second-episode.mp3'})).toBeTruthy()
  expect(within(attachments).queryByRole('link', {name: 'Open audio attachment'})).toBeNull()
})

it('shortens long attachment file names without dropping their endings', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const name = 'a-very-long-podcast-episode-name-that-keeps-going-until-it-is-far-too-long.mp3'
  const entry = {id: 1, feed_id: 2, title: 'An episode', url: 'https://publisher.test/episode', enclosures: [
    {url: `https://media.example.test/${name}`, type: 'audio/mpeg'},
  ], state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const shortened = 'a-very-long-podcast-episode-name-that-k…-is-far-too-long.mp3'
  expect(shortened).toHaveLength(60)
  expect(screen.getByLabelText(`Play ${shortened}`)).toBeTruthy()
  expect(screen.getByRole('link', {name: `Open ${shortened}`})).toBeTruthy()
})

it('leaves picture enclosures out of the attachment section', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', enclosures: [
    {url: 'https://media.example.test/thumbnail.jpg', type: 'image/jpeg'},
  ], state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  expect(screen.queryByRole('region', {name: 'Attachments'})).toBeNull()
})

it('shows media but not a picture from the same enclosure list', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An episode', url: 'https://publisher.test/episode', enclosures: [
    {url: 'https://media.example.test/cover.webp', type: ''},
    {url: 'https://media.example.test/episode.mp3', type: 'audio/mpeg'},
  ], state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  const attachments = screen.getByRole('region', {name: 'Attachments'})
  expect(within(attachments).getByRole('button', {name: 'Play episode.mp3'})).toBeTruthy()
  expect(within(attachments).getByRole('link', {name: 'Open episode.mp3'})).toBeTruthy()
  expect(attachments.textContent).not.toContain('cover.webp')
})

it('leaves the attachment section out when the article has none', () => {
  vi.stubGlobal('matchMedia', () => ({matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', enclosures: [] as NonNullable<Entry['enclosures']>, state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>)
  expect(screen.queryByRole('region', {name: 'Attachments'})).toBeNull()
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

it('lets a clean typography draft follow settings that change elsewhere', () => {
  vi.stubGlobal('matchMedia', () => ({matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  const view = (settings: ReadingSettings) => <QueryClientProvider client={client}>
    <Reader entry={entry} settings={settings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>
  const {rerender} = render(view({...defaultSettings, theme: 'light'}))
  expect(screen.getByLabelText('Theme')).toHaveProperty('value', 'light')
  // Another tab saved new account typography; the clean draft must follow
  // it instead of saving the stale values over the newer choice.
  rerender(view({...defaultSettings, theme: 'dark', font: 'sans'}))
  expect(screen.getByLabelText('Theme')).toHaveProperty('value', 'dark')
  expect(screen.getByLabelText('Font')).toHaveProperty('value', 'sans')
})

it('keeps a dirty typography draft when settings change elsewhere', () => {
  vi.stubGlobal('matchMedia', () => ({matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  const view = (settings: ReadingSettings) => <QueryClientProvider client={client}>
    <Reader entry={entry} settings={settings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>
  const {rerender} = render(view({...defaultSettings, theme: 'light'}))
  fireEvent.change(screen.getByLabelText('Theme'), {target: {value: 'eink'}})
  rerender(view({...defaultSettings, theme: 'dark'}))
  expect(screen.getByLabelText('Theme')).toHaveProperty('value', 'eink')
})

it('reuses a fresh signed content URL across remounts and never across accounts', async () => {
  vi.stubGlobal('matchMedia', () => ({matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  const view = (userID: number) => <QueryClientProvider client={client}>
    <Reader userID={userID} entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>
  const contentRequests = () => vi.mocked(request).mock.calls.filter(([path]) => String(path).includes('content-url')).length
  vi.mocked(request).mockClear()
  const first = render(view(1))
  await waitFor(() => expect(contentRequests()).toBe(1))
  first.unmount()
  // Reopening the same article reuses the still-valid signed URL.
  const second = render(view(1))
  await screen.findByText('An article')
  expect(contentRequests()).toBe(1)
  second.unmount()
  net.online = false
  const offline = render(view(1))
  expect(screen.getByText('Saved text')).toBeTruthy()
  offline.unmount()
  net.online = true
  // Another account never reuses the first account's capability.
  render(view(2))
  await waitFor(() => expect(contentRequests()).toBe(2))
})

it('hides the content error banner while offline, where Try again cannot work', async () => {
  vi.stubGlobal('matchMedia', () => ({matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  vi.mocked(request).mockImplementation(async path => {
    if (String(path).includes('content-url')) throw new Error('Server unreachable')
    return {url: 'https://content.test/content/1'}
  })
  const entry = {id: 1, feed_id: 2, title: 'An article', url: 'https://publisher.test/story', state: {shelf: {value: 'none'}, kept: {value: false}}} as Entry
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  const view = () => <QueryClientProvider client={client}>
    <Reader entry={entry} settings={defaultSettings} actions={{state: e => e.state, act: vi.fn()}} onClose={vi.fn()} onSettings={vi.fn()} renderBody={() => null} />
  </QueryClientProvider>
  const {rerender} = render(view())
  // Online, the failure is reported next to a retry that can work.
  await screen.findByText('Server unreachable')
  expect(screen.getByRole('button', {name: 'Try again'})).toBeTruthy()
  // The connection drops. The disabled query keeps its error, but the banner
  // and its dead button must go; the offline notice already says the state.
  net.online = false
  rerender(view())
  await waitFor(() => expect(screen.queryByRole('button', {name: 'Try again'})).toBeNull())
  expect(screen.queryByText('Server unreachable')).toBeNull()
  expect(screen.getByText('Saved text')).toBeTruthy()
})
