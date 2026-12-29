// @vitest-environment jsdom
import {useState, type ReactElement, type ReactNode} from 'react'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {act as reactAct, cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react'
import {createRoot} from 'react-dom/client'
import type {QueryClient} from '@tanstack/react-query'
import {request, RequestError} from './request'
import {defaultSettings, type ReadingSettings} from './Settings'
import type {Entry, ReaderActions, View} from './reader'
import type {KeyHint} from './ArticleReader'

const {act, entries, listMounted, listSeenChoices, seenChoices} = vi.hoisted(() => {
  const state = (shelf = 'none') => ({shelf:{value:shelf}, kept:{value:false}, seen:{value:'unseen'}})
  return {listMounted: vi.fn(), listSeenChoices: vi.fn(), seenChoices: vi.fn().mockReturnValue(0), act:vi.fn().mockResolvedValue(undefined), entries:[4,5].map(id => ({id, title:`Article ${id}`, subscription_id:8, feed_id:42, url:`https://example.test/${id}`, state:state()}))}
})
vi.mock('react-dom/client',() => ({createRoot:vi.fn()}))
vi.mock('./request',async original => ({...await original<typeof import('./request')>(), request:vi.fn(), setCSRF:vi.fn()}))
vi.mock('./syncBridge',() => ({useReaderSync:() => ({state:(value: Entry) => value.state,act,seenChoices,actRange:vi.fn(),retry:vi.fn(),ready:true,status:'Reading actions synced.',error:''})}))
vi.mock('./offline/Offline',() => ({OfflineStatus:() => null,useOnline:() => true,registerOffline:vi.fn().mockResolvedValue(undefined),clearOffline:vi.fn().mockResolvedValue(undefined)}))
vi.mock('./River',() => ({River: function River({view,actions,onOpen,unreadOnly,onUnreadOnlyChange}: {view: View; actions: ReaderActions; onOpen: (entry: Entry) => void; unreadOnly?: boolean; onUnreadOnlyChange?: (value: boolean) => void}) {
  useState(() => {listMounted(view); listSeenChoices(actions.seenChoices); return null})
  return <section data-unread-only={unreadOnly}><h2>{view.title} list</h2><button aria-pressed={!unreadOnly} onClick={() => onUnreadOnlyChange?.(false)}>Show all</button><button aria-pressed={unreadOnly} onClick={() => onUnreadOnlyChange?.(true)}>Show only unread</button>{entries.map(entry => <button key={entry.id} onClick={() => onOpen(entry as Entry)}>Open {entry.title}</button>)}</section>
}}))
vi.mock('./FrontPage',() => ({FrontPage:({onOpen}: {onOpen: (entry: Entry) => void}) => <section><h2>Front page list</h2><button onClick={() => onOpen(entries[0] as Entry)}>Open front story</button></section>}))
vi.mock('./search/Search', async importOriginal => {
  const actual = await importOriginal<typeof import('./search/Search')>()
  return {...actual, Search: ({onOpen}: {onOpen: (entry: Entry) => void}) => <section><h2>Search results</h2><button onClick={() => onOpen(entries[0] as Entry)}>Open search result</button></section>}
})
vi.mock('./ArticleReader',() => ({Reader:({entry,onClose,onOpen,settings,hints = []}: {entry: Entry; onClose: () => void; onOpen?: (entry: Entry) => void; settings: ReadingSettings; hints?: readonly KeyHint[]}) => <article><h2>{entry.title}</h2><button onClick={onClose}>Back</button>{onOpen && <button onClick={() => onOpen(entries[1] as Entry)}>Open similar</button>}<p data-testid="hints" data-settings-rev={settings.rev}>{hints.map(hint => `${hint.keys.join(' ')}: ${hint.label}`).join('; ')}</p></article>}))
vi.mock('./Onboarding',() => ({Onboarding:({onComplete}: {onComplete: () => void}) => <section><h2>Welcome to Earnest</h2><button onClick={onComplete}>Get started</button></section>}))

let queryClient: QueryClient
beforeEach(async () => {
  HTMLDialogElement.prototype.showModal = function() {this.setAttribute('open','')}
  HTMLDialogElement.prototype.close = function() {this.removeAttribute('open');this.dispatchEvent(new Event('close'))}
  localStorage.setItem('earnest.csrf','token')
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/me') return {user_id:1,principal_id:1}
    if (path === '/v1/settings') return {...defaultSettings,rev:1}
    if (path === '/v1/subscriptions') return [{id:8,feed_id:42,title:'Rust',url:'https://feed.test',deleted:false,folder_id:0,health:{consecutive_failures:0}}]
    if (path === '/v1/entries/4') return entries[0]
    if (path === '/v1/entries/77') throw new RequestError(404, 'Not found')
    if (path === '/v1/entries/5') return new Promise(() => undefined)
    if (path === '/v1/pipeline') return {ask:'disabled'}
    return []
  })
  vi.mocked(createRoot).mockImplementation(() => ({render:(node: ReactNode) => {queryClient = (node as ReactElement<{client: QueryClient}>).props.client; render(node)},unmount:() => undefined}))
})
afterEach(() => {cleanup();localStorage.clear();vi.clearAllMocks()})

async function start(path: string) {
  history.replaceState(null, '', path)
  vi.resetModules()
  await import('./main')
}

it('opens the article named in the URL and closes it with Escape', async () => {
  await start('/feeds/8/articles/4')
  expect(await screen.findByRole('heading',{name:'Article 4'},{timeout:5000})).toBeTruthy()
  await waitFor(() => expect(document.title).toBe('Article 4 · Rust · Earnest'))
  fireEvent.keyDown(document.body,{key:'Escape'})
  await waitFor(() => expect(location.pathname).toBe('/feeds/8'))
  expect(screen.queryByRole('heading',{name:'Article 4'})).toBeNull()
  expect(screen.getByRole('heading',{name:'Rust list'})).toBeTruthy()
})

it('opens from the list with a new history entry and goes back to it', async () => {
  await start('/articles')
  fireEvent.click(await screen.findByRole('button',{name:'Open Article 5'},{timeout:5000}))
  await waitFor(() => expect(location.pathname).toBe('/articles/5'))
  // The list's copy renders the article at once; the refresh behind it
  // (which never answers here) is not waited for.
  expect(await screen.findByRole('heading',{name:'Article 5'})).toBeTruthy()
  await waitFor(() => expect(vi.mocked(request).mock.calls.some(([path]) => path === '/v1/entries/5')).toBe(true))
  fireEvent.click(screen.getByRole('button',{name:'Back'}))
  await waitFor(() => expect(location.pathname).toBe('/articles'))
})

it('keeps a list visit while opening and closing articles, but renews it on intentional parent navigation', async () => {
  const original = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => path === '/v1/settings' ? {...defaultSettings, show_only_unread: true, rev: 1} : original(path, options))
  await start('/feeds/8')
  fireEvent.click(await screen.findByRole('button', {name: 'Open Article 4'}, {timeout: 5000}))
  await screen.findByRole('heading', {name: 'Article 4'})
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', {name: 'Back'}))
  await waitFor(() => expect(location.pathname).toBe('/feeds/8'))
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', {name: 'Open Article 4'}))
  await screen.findByRole('heading', {name: 'Article 4'})
  fireEvent.click(screen.getByRole('link', {name: 'Rust'}))
  await waitFor(() => expect(listMounted).toHaveBeenCalledTimes(2))
})

it.each([false, true])('uses the saved unread default (%s) until the user overrides it for this session', async defaultUnread => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => path === '/v1/settings' ? {...defaultSettings, show_only_unread: defaultUnread, rev: 1} : fallback(path, options))
  await start('/feeds/8')
  await screen.findByRole('heading', {name: 'Rust list'}, {timeout: 5000})
  await waitFor(() => expect(screen.getByRole('button', {name: 'Show only unread'}).getAttribute('aria-pressed')).toBe(String(defaultUnread)))
  fireEvent.click(screen.getByRole('button', {name: defaultUnread ? 'Show all' : 'Show only unread'}))
  expect(screen.getByRole('button', {name: 'Show only unread'}).getAttribute('aria-pressed')).toBe(String(!defaultUnread))
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', {name: 'Open Article 4'}))
  await screen.findByRole('heading', {name: 'Article 4'})
  fireEvent.click(screen.getByRole('button', {name: 'Show only unread'}))
  expect(screen.getByRole('heading', {name: 'Article 4'})).toBeTruthy()
  expect(location.pathname).toBe('/feeds/8/articles/4')
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('link', {name: 'All articles'}))
  await screen.findByRole('heading', {name: 'All articles list'})
  expect(screen.getByRole('button', {name: 'Show only unread', pressed: true})).toBeTruthy()
  expect(vi.mocked(request).mock.calls.some(([path, options]) => path === '/v1/settings' && options?.method === 'PUT')).toBe(false)
  expect(act).not.toHaveBeenCalled()
  cleanup()
  await start('/feeds/8')
  await screen.findByRole('heading', {name: 'Rust list'}, {timeout: 5000})
  await waitFor(() => expect(screen.getByRole('button', {name: 'Show only unread'}).getAttribute('aria-pressed')).toBe(String(defaultUnread)))
})

it('preserves a quick choice when background settings change', async () => {
  await start('/feeds/8')
  await screen.findByRole('heading', {name: 'Rust list'}, {timeout: 5000})
  // Even choosing the already-active All mode is an explicit session choice.
  fireEvent.click(screen.getByRole('button', {name: 'Show all'}))
  reactAct(() => {queryClient.setQueryData(['settings'], {...defaultSettings, show_only_unread: true, rev: 2})})
  await reactAct(async () => {await new Promise(resolve => setTimeout(resolve, 20))})
  expect(screen.getByRole('button', {name: 'Show all', pressed: true})).toBeTruthy()
  expect(queryClient.getQueryData<{show_only_unread: boolean}>(['settings'])?.show_only_unread).toBe(true)
})

it('renews an unread list visit after a quick toggle even when the saved default is All', async () => {
  await start('/feeds/8')
  await screen.findByRole('heading', {name: 'Rust list'}, {timeout: 5000})
  fireEvent.click(screen.getByRole('button', {name: 'Show only unread'}))
  fireEvent.click(screen.getByRole('button', {name: 'Open Article 4'}))
  await screen.findByRole('heading', {name: 'Article 4'})
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', {name: 'Back'}))
  await waitFor(() => expect(location.pathname).toBe('/feeds/8'))
  expect(listMounted).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', {name: 'Open Article 4'}))
  await screen.findByRole('heading', {name: 'Article 4'})
  fireEvent.click(screen.getByRole('link', {name: 'Rust'}))
  await waitFor(() => expect(listMounted).toHaveBeenCalledTimes(2))
  expect(screen.getByRole('button', {name: 'Show only unread', pressed: true})).toBeTruthy()
})

it('opens a front-page story as an explicit read and does not write on render', async () => {
  await start('/front')
  await screen.findByRole('heading', {name: 'Front page list'}, {timeout: 5000})
  expect(act).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', {name: 'Open front story'}))
  await waitFor(() => expect(location.pathname).toBe('/front/articles/4'))
  await waitFor(() => expect(act).toHaveBeenCalledWith(entries[0], 'seen', 'seen', 'passive'))
})

it('marks an article opened from search read, like opening it from a list', async () => {
  await start('/search?q=rust')
  await screen.findByRole('heading', {name: 'Search results'}, {timeout: 5000})
  expect(act).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', {name: 'Open search result'}))
  await waitFor(() => expect(location.pathname).toBe('/front/articles/4'))
  await waitFor(() => expect(act).toHaveBeenCalledWith(entries[0], 'seen', 'seen', 'passive'))
})

it('marks an article opened from the reader read', async () => {
  await start('/feeds/8/articles/4')
  await screen.findByRole('heading', {name: 'Article 4'}, {timeout: 5000})
  expect(act).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', {name: 'Open similar'}))
  await waitFor(() => expect(act).toHaveBeenCalledWith(entries[1], 'seen', 'seen', 'passive'))
})

it('explains an article that no longer exists instead of showing a blank pane', async () => {
  await start('/today/articles/77')
  const problem = await screen.findByRole('heading',{name:'This article is no longer available'},{timeout:5000})
  await waitFor(() => expect(document.activeElement).toBe(problem))
  await waitFor(() => expect(document.title).toBe('Article unavailable · Front page · Earnest'))
})

it('reports an unknown address and a deleted feed in words', async () => {
  await start('/nowhere')
  const heading = await screen.findByRole('heading',{name:'There is nothing at this address'},{timeout:5000})
  await waitFor(() => expect(document.activeElement).toBe(heading))
  cleanup()
  await start('/feeds/99')
  const gone = await screen.findByRole('heading',{name:'This feed is gone'},{timeout:5000})
  await waitFor(() => expect(document.activeElement).toBe(gone))
})

it('offers an undo for a deliberate action and restores the previous value with z', async () => {
  await start('/feeds/8/articles/4')
  await screen.findByRole('heading',{name:'Article 4'},{timeout:5000})
  fireEvent.keyDown(document.body,{key:'k',ctrlKey:true})
  fireEvent.change(screen.getByRole('combobox'),{target:{value:'Mark Done'}})
  fireEvent.keyDown(screen.getByRole('combobox'),{key:'Enter'})
  await waitFor(() => expect(act).toHaveBeenCalledWith(entries[0],'shelf','done','explicit'))
  expect(await screen.findByText('Marked Done.')).toBeTruthy()
  reactAct(() => {fireEvent.keyDown(document.body,{key:'z'})})
  await waitFor(() => expect(act).toHaveBeenLastCalledWith(entries[0],'shelf','none'))
  expect(await screen.findByText('Undone.')).toBeTruthy()
})

// Without it an open that waits to be saved undoes Mark unread.
it('gives the list the count of deliberate read choices', async () => {
  await start('/feeds/8')
  await screen.findByRole('heading', {name: 'Rust list'}, {timeout: 5000})
  expect(listSeenChoices).toHaveBeenCalledWith(seenChoices)
})

it.each([
  {path:'/feeds/8/articles/4', key:'u', shiftKey:false},
  {path:'/front/articles/4', key:'u', shiftKey:false},
  {path:'/feeds/99/articles/4', key:'u', shiftKey:false},
  {path:'/feeds/8/articles/4', key:'U', shiftKey:true},
  // Shift with Caps Lock on can produce a lowercase key.
  {path:'/feeds/8/articles/4', key:'u', shiftKey:true},
])('marks the displayed article unread at $path with $key (Shift: $shiftKey) and closes it with c', async ({path, key, shiftKey}) => {
  await start(path)
  await screen.findByRole('heading',{name:'Article 4'},{timeout:5000})
  // Single-key shortcuts wait for the account's setting to load.
  await waitFor(() => expect(screen.getByTestId('hints').textContent).not.toBe(''))
  fireEvent.keyDown(document.body,{key:'U'})
  expect(act).not.toHaveBeenCalled()
  expect(location.pathname).toBe(path)
  fireEvent.keyDown(document.body,{key,shiftKey})
  await waitFor(() => expect(act).toHaveBeenCalledExactlyOnceWith(entries[0],'seen','unseen','explicit'))
  expect(await screen.findByText('Marked unread.')).toBeTruthy()
  expect(location.pathname).toBe(path)
  fireEvent.keyDown(document.body,{key:'c'})
  await waitFor(() => expect(location.pathname).toBe(path.replace('/articles/4','')))
})

it.each([
  {path:'/feeds/8/articles/4', shortcuts:true, hints:'j k: Next or previous; ?: All shortcuts'},
  {path:'/today/articles/4', shortcuts:true, hints:'?: All shortcuts'},
  // A feed that is gone shows an explanation instead of a list to move through.
  {path:'/feeds/99/articles/4', shortcuts:true, hints:'?: All shortcuts'},
  {path:'/feeds/8/articles/4', shortcuts:false, hints:''},
])('gives the reader at $path the shortcut hints that work there (shortcuts on: $shortcuts)', async ({path, shortcuts, hints}) => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (url, options) => url === '/v1/settings' ? {...defaultSettings, single_key_shortcuts: shortcuts, rev: 1} : fallback(url, options))
  await start(path)
  await screen.findByRole('heading',{name:'Article 4'},{timeout:5000})
  // The off case has no hints even before preferences load. Wait for the
  // reader to render the saved settings before checking for their absence.
  await waitFor(() => expect(screen.getByTestId('hints').getAttribute('data-settings-rev')).toBe('1'))
  await waitFor(() => expect(screen.getByTestId('hints').textContent).toBe(hints))
  if (!shortcuts) {
    fireEvent.keyDown(document.body,{key:'u'})
    fireEvent.keyDown(document.body,{key:'c'})
    expect(act).not.toHaveBeenCalled()
    expect(location.pathname).toBe(path)
    fireEvent.keyDown(document.body,{key:'Escape'})
    await waitFor(() => expect(location.pathname).toBe('/feeds/8'))
  }
})

it('follows go-to shortcuts without letting the second key act on the list', async () => {
  await start('/today')
  await screen.findByRole('heading',{name:'Front page list'},{timeout:5000})
  // Single-key shortcuts wait for the account's setting to load.
  await reactAct(async () => {await new Promise(resolve => setTimeout(resolve, 50))})
  fireEvent.keyDown(document.body,{key:'g'})
  fireEvent.keyDown(document.body,{key:'e'})
  await waitFor(() => expect(location.pathname).toBe('/front'))
  expect(location.search).toBe('?period=weekly')
  expect(act).not.toHaveBeenCalled()
})

it('persists sidebar drops and refreshes folder and feed placement without navigating', async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  let folderID = 0
  let parentID = 0
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/subscriptions/8' && options?.method === 'PATCH') {
      const body = JSON.parse(String(options.body))
      expect(body.op_id).toBeTruthy()
      folderID = body.folder_id
      return {}
    }
    if (path === '/v1/folders/2' && options?.method === 'PATCH') {
      const body = JSON.parse(String(options.body))
      expect(body.op_id).toBeTruthy()
      parentID = body.parent_id
      return {}
    }
    if (path === '/v1/folders') return [{id:1, name:'Parent', parent_id:0}, {id:2, name:'Child', parent_id:parentID}]
    if (path === '/v1/subscriptions') return [{id:8, title:'Rust', url:'https://feed.test', deleted:false, folder_id:folderID}]
    return fallback(path, options)
  })
  await start('/front')
  const feed = await screen.findByRole('link', {name:'Rust'}, {timeout:5000})
  const dataTransfer = {setData: vi.fn(), effectAllowed: '', dropEffect: ''}
  fireEvent.dragStart(feed, {dataTransfer})
  fireEvent.drop(screen.getByRole('link', {name:'Child'}).closest('.nav-folder-row')!, {dataTransfer})
  await waitFor(() => expect(screen.getByText('Moved.')).toBeTruthy())
  expect(screen.getByRole('link', {name:'Child'}).closest('li')!.contains(screen.getByRole('link', {name:'Rust'}))).toBe(true)
  fireEvent.dragStart(screen.getByRole('link', {name:'Child'}), {dataTransfer})
  fireEvent.drop(screen.getByRole('link', {name:'Parent'}).closest('.nav-folder-row')!, {dataTransfer})
  await waitFor(() => expect(screen.getByRole('link', {name:'Parent'}).closest('li')!.contains(screen.getByRole('link', {name:'Child'}))).toBe(true))
  expect(location.pathname).toBe('/front')
  expect(folderID).toBe(2)
  expect(parentID).toBe(1)
})

// C10: the four firstRun cases, each verified against the running app.

// (a) Fresh account, no subscriptions, rev=0: onboarding shows.
it('shows onboarding for a fresh account with no subscriptions and rev 0', async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/subscriptions') return []
    if (path === '/v1/settings') return {...defaultSettings, rev: 0}
    return fallback(path, options)
  })
  await start('/')
  await screen.findByRole('heading', {name: 'Welcome to Earnest'}, {timeout: 5000})
})

// (b) Onboarding started mid-flow, still no subscriptions: stays up even
// when settings rev moves past 0.
it('keeps onboarding up when started mid-flow with still no subscriptions', async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  let rev = 0
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/subscriptions') return []
    if (path === '/v1/settings') return {...defaultSettings, rev}
    return fallback(path, options)
  })
  await start('/')
  await screen.findByRole('heading', {name: 'Welcome to Earnest'}, {timeout: 5000})
  // Clicking inside onboarding marks it as started.
  fireEvent.click(screen.getByRole('heading', {name: 'Welcome to Earnest'}))
  // Settings rev moves past 0 (e.g. the reader changed a preference in
  // another tab). onboardingStarted must keep onboarding visible.
  rev = 5
  reactAct(() => { void queryClient.invalidateQueries({queryKey: ['settings']}) })
  await reactAct(async () => { await new Promise(resolve => setTimeout(resolve, 50)) })
  expect(screen.getByRole('heading', {name: 'Welcome to Earnest'})).toBeTruthy()
})

// (c) The C10 fix: subscriptions exist (OPML import landed) but onboarding
// was started and never finished. Onboarding must NOT reappear.
it('does not show onboarding again once subscriptions exist, even after starting it', async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  let subs: unknown[] = []
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/subscriptions') return subs
    if (path === '/v1/settings') return {...defaultSettings, rev: 0}
    return fallback(path, options)
  })
  await start('/')
  await screen.findByRole('heading', {name: 'Welcome to Earnest'}, {timeout: 5000})
  fireEvent.click(screen.getByRole('heading', {name: 'Welcome to Earnest'}))
  // Simulate an OPML import landing subscriptions.
  subs = [{id: 8, feed_id: 42, title: 'Rust', url: 'https://feed.test', deleted: false, folder_id: 0, health: {consecutive_failures: 0}}]
  reactAct(() => { void queryClient.invalidateQueries({queryKey: ['subscriptions']}) })
  await waitFor(() => expect(screen.queryByRole('heading', {name: 'Welcome to Earnest'})).toBeNull(), {timeout: 5000})
  await screen.findByRole('heading', {name: 'Front page list'}, {timeout: 5000})
})

// (d) Onboarding completed: never shown again.
it('does not show onboarding after it was completed', async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/subscriptions') return []
    if (path === '/v1/settings') return {...defaultSettings, rev: 0}
    return fallback(path, options)
  })
  await start('/')
  await screen.findByRole('heading', {name: 'Welcome to Earnest'}, {timeout: 5000})
  fireEvent.click(screen.getByRole('button', {name: 'Get started'}))
  await waitFor(() => expect(screen.queryByRole('heading', {name: 'Welcome to Earnest'})).toBeNull())
  // onComplete navigates to /front; onboarding must stay hidden there too.
  await waitFor(() => expect(location.pathname).toBe('/front'))
  expect(screen.queryByRole('heading', {name: 'Welcome to Earnest'})).toBeNull()
})
