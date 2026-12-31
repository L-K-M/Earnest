// @vitest-environment jsdom
import {useState} from 'react'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {act, cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react'
import {QueryClient, QueryClientProvider} from '@tanstack/react-query'
import type {Entry, EntryState, ReaderActions} from './reader'
import type {FrontPage as FrontPageData, FrontStory} from './front'
import {newStoryCount} from './front'
import {request} from './request'
import {longDate, longDay, updatedLabel} from './format'
import {FrontPage} from './FrontPage'
import {frontCacheKey} from './front-store'

const {online} = vi.hoisted(() => ({online: {value: true}}))
vi.mock('./request', () => ({request: vi.fn()}))
vi.mock('./offline/Offline', () => ({useOnline: () => online.value}))
vi.mock('./agents/Surfaces', () => ({TodayAgents: () => null, SessionChanges: () => null}))

function state(value: 'seen' | 'unseen' = 'unseen', shelf: 'none' | 'later' | 'done' = 'none'): EntryState {
  const register = (v: 'seen' | 'unseen' | 'none' | 'later' | 'done' | boolean) => ({value: v, rev: 1, actor: 1, occurred_at: '2026-11-12T00:00:00Z', source: ''})
  return {principal: 1, entry_id: 0, state_rev: 1, seen: register(value), shelf: register(shelf), kept: register(false)}
}
function entry(id: number, title = `Story ${id}`, overrides: Partial<Entry> = {}): Entry {
  return {id, title, url: `https://example.test/${id}`, subscription_id: 8, feed_id: 42, deleted: false, state: state(), ...overrides} as Entry
}
function story(id: string, title: string, overrides: Partial<FrontStory> = {}): FrontStory {
  const first = entry(Number(id.replace(/\D/g, '')) || 1, title)
  return {
    id,
    entry: first,
    source_title: 'Lead Source',
    published_at: '2026-11-12T09:00:00Z',
    feed_count: 1,
    excerpt: 'An attributed excerpt.',
    coverage: [{entry: first, source_title: 'Lead Source'}],
    ...overrides,
  }
}
function page(revision: string, stories: FrontStory[], name = 'Across your feeds'): FrontPageData {
  return {
    period: 'daily',
    window_start: '2026-11-11T10:00:00Z',
    window_end: '2026-11-12T10:00:00Z',
    selected_at: '2026-11-12T10:00:00Z',
    revision,
    sections: [{name, stories}],
  }
}

let current: FrontPageData
let subscriptions: {id: number; deleted: boolean}[] = [{id: 8, deleted: false}]
beforeEach(() => {
  current = page('rev-1', [story('entry:1', 'Lead story'), story('entry:2', 'Second story')])
  subscriptions = [{id: 8, deleted: false}]
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/front-page?period=daily') return current
    if (path === '/v1/front-page?period=weekly') return {...current, period: 'weekly'}
    if (path === '/v1/subscriptions') return subscriptions
    throw new Error(`Unexpected request: ${path}`)
  })
})
afterEach(() => {cleanup(); vi.clearAllMocks(); localStorage.clear(); online.value = true})

function mount(period: 'daily' | 'weekly' = 'daily', userID = 1, actions?: ReaderActions) {
  const write = vi.fn().mockResolvedValue(undefined)
  const reader: ReaderActions = actions ?? {act: write, state: value => value.state, deleted: () => false}
  const onOpen = vi.fn()
  const onSelect = vi.fn()
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
  const element = () => <QueryClientProvider client={client}><FrontPage period={period} userID={userID} actions={reader} selected={null} onSelect={onSelect} onOpen={onOpen} since="2026-01-01T00:00:00Z" sessionStart="2026-01-01T00:00:00Z" font="serif" shortcuts={true} reading={false} /></QueryClientProvider>
  const view = render(element())
  // The 30-second poll re-renders the page; rerender stands in for it. A
  // fresh element each time: React bails out on an identical reference.
  const rerender = () => view.rerender(element())
  return {client, onOpen, onSelect, write, actions: reader, container: view.container, rerender}
}

describe('front page rendering', () => {
  it('keeps the server ordering, marks the lead, and labels the windows', async () => {
    mount()
    expect(await screen.findByText('Lead story')).toBeTruthy()
    const cards = document.querySelectorAll('.front-story')
    expect(cards).toHaveLength(2)
    expect(cards[0].classList.contains('lead')).toBe(true)
    expect(cards[0].getAttribute('data-story')).toBe('entry:1')
    expect(cards[1].classList.contains('lead')).toBe(false)
    expect(screen.getByText('Across your feeds')).toBeTruthy()
    expect(screen.getByRole('link', {name: /Past 24 hours/}).getAttribute('href')).toBe('/front')
    expect(screen.getByRole('link', {name: /Past 7 days/}).getAttribute('href')).toBe('/front?period=weekly')
    expect(screen.getByRole('link', {name: /Past 24 hours/}).getAttribute('aria-current')).toBe('page')
  })

  it('shows source, time and feed count without inventing a ranking', async () => {
    current = page('rev-1', [story('entry:3', 'Shared story', {source_title: 'Field Notes', feed_count: 4, published_at: '2026-11-12T08:30:00Z'})])
    mount()
    await screen.findByText('Shared story')
    expect(screen.getByText('Field Notes')).toBeTruthy()
    expect(screen.getByText('Covered by 4 feeds')).toBeTruthy()
    expect(document.querySelector('.front-meta time')?.getAttribute('dateTime')).toBe('2026-11-12T08:30:00Z')
  })

  it('keeps the refresh status in the layout after loading finishes', async () => {
    mount()
    await screen.findByText('Lead story')
    await waitFor(() => {
      const status = document.querySelector('.front-updating')
      expect(status).not.toBeNull()
      expect(status?.textContent).toBe('')
    })
  })

  it('shows the excerpt once, without repeating the byline as an attribution', async () => {
    mount()
    expect(await screen.findAllByText('An attributed excerpt.')).toHaveLength(2)
    expect(screen.queryByText(/Excerpt from/)).toBeNull()
  })

  it('sets a newspaper dateline and a clock-only updated line', async () => {
    mount()
    await screen.findByText('Lead story')
    const dateline = document.querySelector('.front-date time')!
    // The dateline names the day, not the clock; the full timestamp stays in
    // the title. The updated line repeats neither the date nor the year.
    expect(dateline.textContent).toBe(longDay('2026-11-12T10:00:00Z'))
    expect(dateline.textContent).not.toBe(longDate('2026-11-12T10:00:00Z'))
    expect(dateline.getAttribute('title')).toBe(longDate('2026-11-12T10:00:00Z'))
    const updated = document.querySelector('.front-updated time')!
    expect(updated.textContent).toBe(updatedLabel(updated.getAttribute('dateTime')!))
    expect(updated.textContent).not.toContain('2026')
  })

  it('names the weekday for a stored page from yesterday', async () => {
    const yesterday = new Date(Date.now() - 86_400_000)
    localStorage.setItem(frontCacheKey(1, 'daily'), JSON.stringify({page: page('rev-cached', [story('entry:15', 'Cached story')]), updated_at: yesterday.toISOString()}))
    vi.mocked(request).mockRejectedValue(new Error('Offline'))
    online.value = false
    mount()
    await screen.findByText('Cached story')
    const updated = document.querySelector('.front-updated time')!
    expect(updated.textContent).toBe(updatedLabel(yesterday.toISOString()))
    expect(updated.textContent).toContain(yesterday.toLocaleDateString(undefined, {weekday: 'long'}))
    expect(updated.textContent).not.toBe(yesterday.toLocaleTimeString(undefined, {timeStyle: 'short'}))
  })

  it('names the date for a stored page from last week', async () => {
    const lastWeek = new Date(Date.now() - 10 * 86_400_000)
    localStorage.setItem(frontCacheKey(1, 'daily'), JSON.stringify({page: page('rev-cached', [story('entry:15', 'Cached story')]), updated_at: lastWeek.toISOString()}))
    vi.mocked(request).mockRejectedValue(new Error('Offline'))
    online.value = false
    mount()
    await screen.findByText('Cached story')
    const updated = document.querySelector('.front-updated time')!
    expect(updated.textContent).toBe(updatedLabel(lastWeek.toISOString()))
    expect(updated.textContent).toContain(lastWeek.toLocaleDateString(undefined, {month: 'short', day: 'numeric'}))
  })

  it('names the day once midnight passes while the page is open', async () => {
    vi.useFakeTimers()
    try {
      vi.setSystemTime(new Date(2026, 10, 12, 23, 55))
      const stored = new Date(2026, 10, 12, 23, 30)
      localStorage.setItem(frontCacheKey(1, 'daily'), JSON.stringify({page: page('rev-cached', [story('entry:15', 'Cached story')]), updated_at: stored.toISOString()}))
      vi.mocked(request).mockRejectedValue(new Error('Offline'))
      online.value = false
      const {rerender} = mount()
      await act(async () => {})
      // Same day: the clock time only, no weekday.
      let updated = document.querySelector('.front-updated time')!
      expect(updated.textContent).toBe(updatedLabel(stored.toISOString(), new Date(2026, 10, 12, 23, 55)))
      expect(updated.textContent).not.toContain(',')
      // Midnight passes; the next render (the poll drives these) names the
      // day the paper was loaded.
      vi.setSystemTime(new Date(2026, 10, 13, 0, 5))
      act(() => rerender())
      updated = document.querySelector('.front-updated time')!
      expect(updated.textContent).toContain(stored.toLocaleDateString(undefined, {weekday: 'long'}))
    } finally {
      vi.useRealTimers()
    }
  })

  it('renders a cached summary with provenance and expandable passages', async () => {
    current = page('rev-1', [story('entry:4', 'Summarized story', {
      summary: {
        model: 'test-model',
        prompt_version: 'front-page-v1',
        generated_at: '2026-11-12T10:05:00Z',
        excerpt_notice: 'Some sources gave excerpts only.',
        claims: [{text: 'A grounded sentence.', verified: true, citations: [{entry_id: 4, content_hash: 'h', verified: true, passages: ['The exact passage.']}]}],
      },
    })])
    mount()
    await screen.findByText('A grounded sentence.')
    expect(screen.getByText(/Summary of linked coverage/)).toBeTruthy()
    expect(screen.getByText('Some sources gave excerpts only.')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', {name: 'Citations'}))
    expect(screen.getByText('The exact passage.')).toBeTruthy()
  })

  it('expands coverage links to the other originals without opening them', async () => {
    const first = entry(5, 'Representative headline')
    const second = entry(6, 'Other original headline')
    current = page('rev-1', [story('entry:5', 'Representative headline', {
      coverage: [{entry: first, source_title: 'First Source'}, {entry: second, source_title: 'Second Source'}],
      feed_count: 2,
    })])
    const {onOpen} = mount()
    await screen.findByText('Representative headline')
    expect(screen.queryByText(/Second Source/)).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: /Other sources/}))
    expect(screen.getByText(/Second Source/)).toBeTruthy()
    expect(onOpen).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('link', {name: /Second Source/}))
    expect(onOpen).toHaveBeenCalledWith(second)
  })

  it.each([
    [{seen: 'seen', shelf: 'none'}, {seen: 'unseen', shelf: 'done'}, true],
    [{seen: 'seen', shelf: 'none'}, {seen: 'unseen', shelf: 'none'}, false],
  ] as const)('marks a story read only when every coverage article is seen or Done', async (first, second, read) => {
    const a = entry(7, 'Partial story')
    const b = entry(8, 'Other original')
    current = page('rev-1', [story('entry:7', 'Partial story', {
      coverage: [{entry: a, source_title: 'First'}, {entry: b, source_title: 'Second'}],
      feed_count: 2,
    })])
    const states = new Map<number, EntryState>([[7, state(first.seen, first.shelf)], [8, state(second.seen, second.shelf)]])
    mount('daily', 1, {act: vi.fn(), state: value => states.get(value.id) ?? value.state, deleted: () => false})
    await screen.findByText('Partial story')
    if (read) expect(screen.getByText('Read')).toBeTruthy()
    else expect(screen.queryByText('Read')).toBeNull()
  })

  it('renders text only when the picture is absent or fails', async () => {
    current = page('rev-1', [story('entry:9', 'No picture', {image_url: undefined})])
    const {container} = render(<QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}><FrontPage period="daily" userID={1} actions={{act: vi.fn(), state: value => value.state}} selected={null} onSelect={vi.fn()} onOpen={vi.fn()} since="" sessionStart="" font="serif" shortcuts={true} reading={false} /></QueryClientProvider>)
    await screen.findByText('No picture')
    expect(container.querySelector('img.front-image')).toBeNull()
    cleanup()

    current = page('rev-1', [story('entry:10', 'Broken picture', {image_url: '/v1/entries/10/image?v=hash'})])
    const {container: brokenContainer} = mount()
    await screen.findByText('Broken picture')
    const image = brokenContainer.querySelector('img.front-image')
    expect(image?.getAttribute('src')).toBe('/v1/entries/10/image?v=hash')
    fireEvent.error(image!)
    await waitFor(() => expect(brokenContainer.querySelector('img.front-image')).toBeNull())
  })

  it('keeps section ids distinct when two names sanitize alike', async () => {
    current = {
      ...page('rev-1', []),
      sections: [
        {name: 'World News', stories: [story('entry:1', 'First story')]},
        {name: 'World-News', stories: [story('entry:2', 'Second story')]},
      ],
    }
    mount()
    await screen.findByText('First story')
    const sections = [...document.querySelectorAll('.front-section')]
    expect(sections).toHaveLength(2)
    const ids = sections.map(section => section.getAttribute('aria-labelledby'))
    expect(new Set(ids).size).toBe(2)
    for (const id of ids) expect(document.getElementById(id!)).not.toBeNull()
  })
})

describe('front page opening and refresh', () => {
  it('opens the representative and never writes during render, tab switch or coverage expansion', async () => {
    const first = entry(11, 'Openable story')
    const second = entry(12, 'Coverage story')
    current = page('rev-1', [story('entry:11', 'Openable story', {
      coverage: [{entry: first, source_title: 'First'}, {entry: second, source_title: 'Second'}],
      feed_count: 2,
    })])
    const {onOpen, write} = mount()
    await screen.findByText('Openable story')
    expect(write).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', {name: /Other sources/}))
    expect(write).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('link', {name: /Coverage story/}).closest('a')!)
    expect(write).not.toHaveBeenCalled()
    expect(onOpen).toHaveBeenCalledWith(second)
    fireEvent.click(screen.getByRole('link', {name: 'Openable story'}))
    expect(onOpen).toHaveBeenCalledWith(first)
  })

  it('applies new coverage after one explicit refresh', async () => {
    mount()
    await screen.findByText('Lead story')
    current = page('rev-2', [story('entry:3', 'Updated lead')])
    fireEvent.click(screen.getByRole('button', {name: 'Refresh'}))
    await screen.findByText('Updated lead')
    expect(screen.queryByText('Lead story')).toBeNull()
    expect(screen.queryByText('New coverage available')).toBeNull()
  })

  it('removes a deleted source’s image, excerpt and summary while retaining other coverage', async () => {
    const first = entry(1, 'Deleted original')
    const second = entry(2, 'Remaining original', {feed_id: 43})
    current = page('rev-1', [story('cluster:1', 'Deleted original', {
      entry: first, image_url: '/v1/entries/1/image', feed_count: 2,
      coverage: [{entry: first, source_title: 'Removed source'}, {entry: second, source_title: 'Remaining source'}],
      summary: {model: 'test', prompt_version: 'v1', generated_at: '2026-11-12T10:00:00Z',
        claims: [{text: 'Summary from removed source', verified: true, citations: [{entry_id: 1, content_hash: 'hash', passages: ['Removed passage'], verified: true}]}]},
    })])
    mount('daily', 1, {act: vi.fn(), state: value => value.state, deleted: value => value.id === 1})
    await screen.findByText('Remaining original')
    expect(screen.queryByText('Summary from removed source')).toBeNull()
    expect(screen.queryByText('An attributed excerpt.')).toBeNull()
    expect(document.querySelector('.front-image')).toBeNull()
    expect(screen.queryByText('Covered by 2 feeds')).toBeNull()
    expect(screen.getByText('Remaining source')).toBeTruthy()
  })

  it('holds the visit order until New coverage available is explicitly refreshed', async () => {
    current = page('rev-1', [story('entry:13', 'Old coverage')])
    const {client} = mount()
    await screen.findByText('Old coverage')
    current = page('rev-2', [story('entry:14', 'New coverage')])
    await act(async () => {await client.refetchQueries({queryKey: ['front', 1, 'daily']})})
    await waitFor(() => expect(screen.getByText('New coverage available')).toBeTruthy())
    expect(screen.getByText('· 1 new story')).toBeTruthy()
    expect(screen.queryByText('New coverage')).toBeNull()
    expect(screen.getByText('Old coverage')).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', {name: 'Refresh'}).at(-1)!)
    await screen.findByText('New coverage')
    expect(screen.queryByText('Old coverage')).toBeNull()
  })

  it('counts the new stories beside the refresh offer', async () => {
    current = page('rev-1', [story('entry:21', 'Kept story')])
    const {client} = mount()
    await screen.findByText('Kept story')
    current = page('rev-2', [story('entry:21', 'Kept story'), story('entry:22', 'Fresh one'), story('entry:24', 'Fresh two')])
    await act(async () => {await client.refetchQueries({queryKey: ['front', 1, 'daily']})})
    await waitFor(() => expect(screen.getByText('· 2 new stories')).toBeTruthy())
    expect(screen.getByText('New coverage available')).toBeTruthy()
  })

  it('keeps the plain offer when a new revision brings no new story', async () => {
    current = page('rev-1', [story('entry:25', 'Same story')])
    const {client} = mount()
    await screen.findByText('Same story')
    current = page('rev-2', [story('entry:25', 'Same story')])
    await act(async () => {await client.refetchQueries({queryKey: ['front', 1, 'daily']})})
    await waitFor(() => expect(screen.getByText('New coverage available')).toBeTruthy())
    expect(screen.queryByText(/· \d+ new/)).toBeNull()
  })

  it('applies waiting coverage even mid-fetch, ends the highlight and keeps focus', async () => {
    current = page('rev-1', [story('entry:13', 'Old coverage')])
    const {client} = mount()
    await screen.findByText('Old coverage')
    // Let the mount-time masthead focus settle before the button takes it.
    await waitFor(() => expect(document.activeElement?.classList.contains('front-title')).toBe(true))
    current = page('rev-2', [story('entry:14', 'New coverage')])
    await act(async () => { await client.refetchQueries({queryKey: ['front', 1, 'daily']}) })
    await screen.findByText('New coverage available')
    // A background fetch starts and never settles: the button must still work.
    vi.mocked(request).mockImplementation(() => new Promise(() => {}))
    void client.refetchQueries({queryKey: ['front', 1, 'daily']})
    await waitFor(() => expect(document.querySelector('.front-updating')?.textContent).toBe('Updating…'))
    const button = screen.getByRole('button', {name: 'Refresh'}) as HTMLButtonElement
    expect(button.disabled).toBe(false)
    expect(button.className).toContain('front-refresh-waiting')
    button.focus()
    fireEvent.click(button)
    await screen.findByText('New coverage')
    expect(screen.queryByText('Old coverage')).toBeNull()
    // The highlight ends, the status slot no longer offers coverage, the
    // button stays enabled, and the pressed button keeps the focus.
    expect(button.className).not.toContain('front-refresh-waiting')
    expect(button.disabled).toBe(false)
    expect(document.querySelector('.front-updating')?.textContent).not.toBe('New coverage available')
    expect(document.activeElement).toBe(button)
  })

  // On first run the page loads before the first fetches land. An empty page
  // has no order to protect, so newer coverage replaces it without a click.
  it('shows new coverage at once while the visit shows no stories', async () => {
    current = page('rev-1', [])
    const {client} = mount()
    await screen.findByText('No stories in this window')
    current = page('rev-2', [story('entry:16', 'First coverage')])
    await act(async () => {await client.refetchQueries({queryKey: ['front', 1, 'daily']})})
    await screen.findByText('First coverage')
    expect(screen.queryByText('New coverage available')).toBeNull()
    expect(screen.queryByText('No stories in this window')).toBeNull()
  })

  it('uses the persisted page per account and period with its updated time', async () => {
    const cached = page('rev-cached', [story('entry:15', 'Cached story')])
    localStorage.setItem(frontCacheKey(1, 'daily'), JSON.stringify({page: cached, updated_at: '2026-11-12T08:00:00Z'}))
    vi.mocked(request).mockRejectedValue(new Error('Offline'))
    online.value = false
    mount()
    await screen.findByText('Cached story')
    expect(screen.getByText(/Updated/)).toBeTruthy()
    expect(screen.getByText(/Offline/)).toBeTruthy()
    expect(screen.queryByText('Lead story')).toBeNull()
  })

  it('does not show another account’s cached page', async () => {
    localStorage.setItem(frontCacheKey(1, 'daily'), JSON.stringify({page: page('rev-cached', [story('entry:16', 'Private cached story')]), updated_at: '2026-11-12T08:00:00Z'}))
    current = page('rev-other', [])
    mount('daily', 2)
    await screen.findByText('No stories in this window')
    expect(screen.queryByText('Private cached story')).toBeNull()
  })
})

describe('newStoryCount', () => {
  it('counts only the stories the waiting edition adds, ignoring re-ranking', () => {
    const displayed = page('rev-1', [story('entry:1', 'A'), story('entry:2', 'B')])
    expect(newStoryCount(displayed, page('rev-2', [story('entry:2', 'B'), story('entry:1', 'A')]))).toBe(0)
    expect(newStoryCount(displayed, page('rev-2', [story('entry:3', 'C'), story('entry:1', 'A')]))).toBe(1)
    expect(newStoryCount(displayed, page('rev-2', []))).toBe(0)
    expect(newStoryCount(page('rev-1', []), page('rev-2', [story('entry:4', 'D')]))).toBe(1)
  })
})

describe('keyboard movement', () => {
  function mountKeyboard(shortcuts = true, reading = false) {
    const onOpen = vi.fn()
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
    function Harness() {
      const [selected, setSelected] = useState<Entry | null>(null)
      return <FrontPage period="daily" userID={1} actions={{act: vi.fn().mockResolvedValue(undefined), state: value => value.state, deleted: () => false}} selected={selected} onSelect={setSelected} onOpen={onOpen} since="2026-01-01T00:00:00Z" sessionStart="2026-01-01T00:00:00Z" font="serif" shortcuts={shortcuts} reading={reading} />
    }
    const view = render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>)
    return {onOpen, container: view.container}
  }
  function headlineLinks(container: HTMLElement) {
    return [...container.querySelectorAll<HTMLElement>('.front-story')].map(article => article.querySelector<HTMLElement>('.front-headline a')!)
  }
  it('moves through stories with j and k, focusing each headline link', async () => {
    const {container} = mountKeyboard()
    await screen.findByText('Lead story')
    const links = headlineLinks(container)
    fireEvent.keyDown(document.body, {key: 'j'})
    expect(document.activeElement).toBe(links[0])
    fireEvent.keyDown(document.body, {key: 'j'})
    expect(document.activeElement).toBe(links[1])
    fireEvent.keyDown(document.body, {key: 'k'})
    expect(document.activeElement).toBe(links[0])
  })
  it('opens the selected story with o', async () => {
    const {onOpen, container} = mountKeyboard()
    await screen.findByText('Lead story')
    fireEvent.keyDown(document.body, {key: 'j'})
    fireEvent.keyDown(document.body, {key: 'j'})
    fireEvent.keyDown(document.body, {key: 'o'})
    expect(onOpen).toHaveBeenCalledTimes(1)
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({id: 2}))
    expect(headlineLinks(container).length).toBeGreaterThan(1)
  })
  it('opens the next story in place while one is being read', async () => {
    const {onOpen} = mountKeyboard(true, true)
    await screen.findByText('Lead story')
    fireEvent.keyDown(document.body, {key: 'j'})
    expect(onOpen).toHaveBeenCalledTimes(1)
  })
  it('ignores a held key for opening but keeps it for movement', async () => {
    const {onOpen, container} = mountKeyboard()
    await screen.findByText('Lead story')
    fireEvent.keyDown(document.body, {key: 'o', repeat: true})
    expect(onOpen).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, {key: 'j', repeat: true})
    expect(document.activeElement).toBe(headlineLinks(container)[0])
  })
  it('does not move when single-key shortcuts are off', async () => {
    mountKeyboard(false)
    await screen.findByText('Lead story')
    fireEvent.keyDown(document.body, {key: 'j'})
    expect(document.activeElement).toBe(document.body)
  })
})

describe('keyboard story actions', () => {
  function mountActions(shortcutsOrActions: boolean | Partial<ReaderActions> = true, reading = false, initial: Entry | null = null) {
    const actions: ReaderActions = typeof shortcutsOrActions === 'object'
      ? {act: vi.fn().mockResolvedValue(undefined), state: value => value.state, deleted: () => false, ...shortcutsOrActions}
      : {act: vi.fn().mockResolvedValue(undefined), state: value => value.state, deleted: () => false}
    const shortcuts = typeof shortcutsOrActions === 'boolean' ? shortcutsOrActions : true
    const onOpen = vi.fn()
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}})
    function Harness() {
      const [selected, setSelected] = useState<Entry | null>(initial)
      return <FrontPage period="daily" userID={1} actions={actions} selected={selected} onSelect={setSelected} onOpen={onOpen} since="2026-01-01T00:00:00Z" sessionStart="2026-01-01T00:00:00Z" font="serif" shortcuts={shortcuts} reading={reading} />
    }
    const view = render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>)
    return {actions, onOpen, container: view.container, unmount: view.unmount}
  }
  function selectFirst(container: HTMLElement) {
    fireEvent.keyDown(document.body, {key: 'j'})
    const id = Number(container.querySelector<HTMLElement>('.front-story')!.dataset.entry)
    return id
  }
  it('starts at the last headline with k without opening or marking it read', async () => {
    const {actions, onOpen, container} = mountActions()
    await screen.findByText('Lead story')
    fireEvent.keyDown(document.body, {key: 'k'})
    expect(document.activeElement).toBe([...container.querySelectorAll('.front-headline a')].at(-1))
    expect(onOpen).not.toHaveBeenCalled()
    expect(actions.act).not.toHaveBeenCalled()
  })

  it('leaves typing alone when a story is selected', async () => {
    const {actions, onOpen, container} = mountActions()
    await screen.findByText('Lead story')
    selectFirst(container)
    const input = document.createElement('input')
    container.appendChild(input)
    input.focus()
    for (const key of ['j', 'o', 'e']) fireEvent.keyDown(input, {key})
    expect(document.activeElement).toBe(input)
    expect(onOpen).not.toHaveBeenCalled()
    expect(actions.act).not.toHaveBeenCalled()
  })

  it('moves from the current story while acting on the open secondary source', async () => {
    const source = entry(4, 'Other source')
    current = page('rev-1', [
      story('entry:1', 'Lead story'),
      story('entry:2', 'Second story', {coverage: [
        {entry: entry(2, 'Second story'), source_title: 'Headline'},
        {entry: source, source_title: 'Other'},
      ]}),
      story('entry:3', 'Next story'),
    ])
    const {actions, onOpen} = mountActions(true, true, source)
    await screen.findByText('Second story')
    fireEvent.keyDown(document.body, {key: 'f'})
    expect(actions.act).toHaveBeenCalledWith(source, 'kept', true)
    fireEvent.keyDown(document.body, {key: 'j'})
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({id: 3}))
  })

  it('does not open or change a selection that has since been deleted', async () => {
    current = page('rev-1', [story('entry:1', 'Original', {coverage: [
      {entry: entry(1), source_title: 'Removed'},
      {entry: entry(2, 'Replacement'), source_title: 'Remaining'},
    ]})])
    const {actions, onOpen} = mountActions({deleted: value => value.id === 1}, false, entry(1))
    await screen.findByText('Replacement')
    fireEvent.keyDown(document.body, {key: 'e'})
    fireEvent.keyDown(document.body, {key: 'o'})
    expect(actions.act).not.toHaveBeenCalled()
    expect(onOpen).not.toHaveBeenCalled()
  })

  it('archives, snoozes, stars and marks the selected story read', async () => {
    let later = false
    const act = vi.fn(async (_entry: Entry, register: Parameters<ReaderActions['act']>[1], value: Parameters<ReaderActions['act']>[2]) => {
      if (register === 'shelf' && (value === 'later' || value === 'none')) later = value === 'later'
    })
    const {actions, container} = mountActions({state: () => state('unseen', later ? 'later' : 'none'), act})
    await screen.findByText('Lead story')
    const id = selectFirst(container)
    fireEvent.keyDown(document.body, {key: 'e'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'shelf', 'done')
    fireEvent.keyDown(document.body, {key: 's'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'shelf', 'later')
    fireEvent.keyDown(document.body, {key: 's'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'shelf', 'none')
    fireEvent.keyDown(document.body, {key: 'f'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'kept', true)
    fireEvent.keyDown(document.body, {key: 'm'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'seen', 'unseen')
  })
  it('marks the selected story unread with u and Shift+U, but leaves them to the app while reading', async () => {
    const {actions, container, unmount} = mountActions()
    await screen.findByText('Lead story')
    const id = selectFirst(container)
    fireEvent.keyDown(document.body, {key: 'u'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'seen', 'unseen')
    fireEvent.keyDown(document.body, {key: 'U', shiftKey: true})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'seen', 'unseen')
    expect(actions.act).toHaveBeenCalledTimes(2)
    unmount()
    const reading = mountActions(true, true)
    await screen.findByText('Lead story')
    selectFirst(reading.container)
    fireEvent.keyDown(document.body, {key: 'u'})
    expect(reading.actions.act).not.toHaveBeenCalled()
  })
  it('opens the original story in a new tab with v', async () => {
    const open = vi.fn()
    const original = window.open
    window.open = open
    try {
      const {container} = mountActions()
      await screen.findByText('Lead story')
      const id = selectFirst(container)
      fireEvent.keyDown(document.body, {key: 'v'})
      expect(open).toHaveBeenCalledWith(`https://example.test/${id}`, '_blank', 'noopener,noreferrer')
    } finally {
      window.open = original
    }
  })
  it('opens the selection with Enter, but leaves Enter to focused controls', async () => {
    const {onOpen, container} = mountActions()
    await screen.findByText('Lead story')
    selectFirst(container)
    const button = container.querySelector<HTMLElement>('.front-refresh button') ?? container.querySelector<HTMLElement>('button')!
    button.focus()
    fireEvent.keyDown(button, {key: 'Enter'})
    expect(onOpen).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, {key: 'Enter'})
    expect(onOpen).toHaveBeenCalledTimes(1)
  })
  it('ignores actions with nothing selected, held keys, modifiers, composition and media keys', async () => {
    const {actions, container} = mountActions()
    await screen.findByText('Lead story')
    for (const key of ['e', 's', 'f', 'm', 'u', 'v', 'Enter']) fireEvent.keyDown(document.body, {key})
    expect(actions.act).not.toHaveBeenCalled()
    const id = selectFirst(container)
    fireEvent.keyDown(document.body, {key: 'e', repeat: true})
    fireEvent.keyDown(document.body, {key: 'e', ctrlKey: true})
    fireEvent.keyDown(document.body, {key: 'e', isComposing: true})
    fireEvent.keyDown(document.body, {key: 'MediaPlay'})
    expect(actions.act).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, {key: 'e'})
    expect(actions.act).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'shelf', 'done')
  })
  it('surfaces a failed action and recovers after the next save', async () => {
    const failing = vi.fn<ReaderActions['act']>().mockRejectedValueOnce(new Error('The server refused the change.')).mockResolvedValue(undefined)
    const {container} = mountActions({act: failing})
    await screen.findByText('Lead story')
    const id = selectFirst(container)
    fireEvent.keyDown(document.body, {key: 'e'})
    await screen.findByRole('alert')
    expect(screen.getByRole('alert').textContent).toContain('The server refused the change.')
    fireEvent.keyDown(document.body, {key: 'e'})
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(failing).toHaveBeenLastCalledWith(expect.objectContaining({id}), 'shelf', 'done')
  })
})

describe('the empty paper', () => {
  it('offers import and subscribe instead of blaming the window when no feeds exist', async () => {
    subscriptions = []
    current = page('rev-1', [])
    mount()
    expect(await screen.findByText('No feeds, no news.')).toBeTruthy()
    expect(screen.queryByText('No stories in this window')).toBeNull()
    const opml = screen.getByRole('link', {name: 'Import an OPML file'})
    const subscribe = screen.getByRole('link', {name: 'subscribe by address'})
    expect(opml.getAttribute('href')).toBe('/feeds#opml')
    expect(subscribe.getAttribute('href')).toBe('/feeds#subscribe')
  })

  it('treats an all-deleted subscription list as no feeds', async () => {
    subscriptions = [{id: 8, deleted: true}]
    current = page('rev-1', [])
    mount()
    expect(await screen.findByText('No feeds, no news.')).toBeTruthy()
  })

  it('keeps the window message when feeds exist but nothing matched', async () => {
    current = page('rev-1', [])
    mount()
    expect(await screen.findByText('No stories in this window')).toBeTruthy()
    expect(screen.queryByText('No feeds, no news.')).toBeNull()
  })
})
