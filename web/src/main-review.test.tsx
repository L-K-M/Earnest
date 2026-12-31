// @vitest-environment jsdom
import {useState, type ReactElement, type ReactNode} from 'react'
import {afterEach,beforeAll,beforeEach,expect,it,vi} from 'vitest'
import {act,cleanup,fireEvent,render,screen,waitFor} from '@testing-library/react'
import type {QueryClient} from '@tanstack/react-query'
import {request, RequestError} from './request'
import {clearOffline} from './offline/Offline'
import {defaultSettings} from './Settings'
import type {Entry} from './reader'
import type {FrontPage} from './front'

const sync = vi.hoisted(() => ({refresh:null as null | ((reason?: 'generation') => void), act:vi.fn(), state:vi.fn<(entry: Entry) => Entry["state"]>(), initiallyReady: true, setReady: null as null | ((ready: boolean) => void)}))
let app: ReactElement<{client: QueryClient}>
vi.mock('react-dom/client',() => ({createRoot:() => ({render:(node:ReactNode) => {app=node as typeof app}})}))
vi.mock('./request',async importOriginal => ({RequestError:(await importOriginal<typeof import('./request')>()).RequestError,SESSION_ENDED:(await importOriginal<typeof import('./request')>()).SESSION_ENDED,request:vi.fn(),setCSRF:vi.fn()}))
vi.mock('./offline/Offline',() => ({OfflineStatus:() => null,useOnline:() => true,registerOffline:vi.fn().mockResolvedValue(undefined),clearOffline:vi.fn()}))
vi.mock('./syncBridge',() => ({useReaderSync:(_identity:unknown,refresh:NonNullable<typeof sync.refresh>) => {
  const [ready, setReady] = useState(sync.initiallyReady)
  sync.refresh = refresh
  sync.setReady = setReady
  return {state:sync.state,act:sync.act,retry:vi.fn(),ready,status:'Synced',error:''}
}}))
vi.mock('./River',() => ({River:() => <main>Today articles</main>}))
vi.mock('./ArticleReader',() => ({Reader:({entry}:{entry:Entry}) => <article>{entry.title}</article>}))

const emptyFrontPage: FrontPage = {
  period: 'daily', revision: 'empty', sections: [],
  window_start: '2026-12-01T12:00:00Z', window_end: '2026-12-02T12:00:00Z',
  selected_at: '2026-12-02T12:00:00Z',
}

beforeAll(async () => {await import('./main')})
beforeEach(() => {
  app.props.client.clear()
  sync.initiallyReady = true
  sync.act.mockResolvedValue(undefined)
  sync.state.mockImplementation(entry => entry.state)
  localStorage.setItem('earnest.csrf','test-session')
  vi.mocked(clearOffline).mockResolvedValue(undefined)
  vi.mocked(request).mockImplementation(async path => {
    if (path === '/v1/me') return {user_id:1,principal_id:1}
    if (path === '/v1/session/login') return {csrf_token:'new-test-session'}
    if (path === '/v1/settings') return {...defaultSettings,rev:1}
    if (path === '/v1/front-page?period=daily') return emptyFrontPage
    if (path === '/v1/notifications/42') return {entry_ids:[7]}
    if (path === '/v1/entries/7') return {id:7,title:'Notification article',state:{seen:{value:'unseen',rev:2},shelf:{value:'none'},kept:{value:false}}}
    return []
  })
})
afterEach(() => {cleanup();app.props.client.clear();localStorage.clear();history.replaceState(null,'','/');vi.resetAllMocks()})

it('consumes only the notification parameter and does not reopen it after signing in again',async () => {
  history.replaceState(null,'','/?notification=42&keep=yes#workspace')
  render(app)
  await screen.findByText('Notification article')
  await waitFor(() => expect(sync.act).toHaveBeenCalledWith(expect.objectContaining({id:7}),'seen','seen','passive'))
  expect(location.search).toBe('?keep=yes')
  expect(location.hash).toBe('#workspace')
  fireEvent.click(screen.getByRole('button',{name:'Sign out'}))
  await screen.findByRole('button',{name:'Sign in'})
  fireEvent.change(screen.getByLabelText('Username'),{target:{value:'reader'}})
  fireEvent.change(screen.getByLabelText('Password'),{target:{value:'password'}})
  fireEvent.click(screen.getByRole('button',{name:'Sign in'}))
  await screen.findByRole('button',{name:'Sign out'})
  expect(vi.mocked(request).mock.calls.filter(([path]) => path === '/v1/notifications/42')).toHaveLength(1)
  expect(screen.queryByText('Notification article')).toBeNull()
})

it('opens a notification immediately and marks it read after sync restores', async () => {
  sync.initiallyReady = false
  history.replaceState(null,'','/?notification=42')
  render(app)
  await screen.findByText('Notification article')
  expect(sync.act).not.toHaveBeenCalled()
  act(() => sync.setReady!(true))
  await waitFor(() => expect(sync.act).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({id:7}),'seen','seen','passive'))
})

it('does not mark a notification article read when it is already seen',async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/entries/7') return {id:7,title:'Notification article',state:{seen:{value:'seen'},shelf:{value:'none'},kept:{value:false}}}
    return fallback(path, options)
  })
  history.replaceState(null,'','/?notification=42')
  render(app)
  await screen.findByText('Notification article')
  expect(sync.act).not.toHaveBeenCalled()
})

it('uses the newer server read state when opening a notification', async () => {
  sync.state.mockImplementation(entry => ({...entry.state, seen: {...entry.state.seen, value: 'seen', rev: 1}}))
  history.replaceState(null,'','/?notification=42')
  render(app)
  await screen.findByText('Notification article')
  await waitFor(() => expect(sync.act).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({id:7}),'seen','seen','passive'))
})

async function advance(ms: number) {
  await act(async () => { await vi.advanceTimersByTimeAsync(ms) })
}

/**
 * Renders the app until the subscriptions have been asked for once. The Sign out
 * button is there earlier, and on a slow machine the first load would then be
 * counted as a refresh.
 */
async function renderLoaded() {
  render(app)
  await screen.findByRole('button',{name:'Sign out'})
  const count = () => vi.mocked(request).mock.calls.filter(([path]) => path === '/v1/subscriptions').length
  await waitFor(() => expect(count()).toBeGreaterThan(0))
  return {before: count(), count}
}

it('coalesces sync-driven resource refreshes into one burst', async () => {
  const {before, count} = await renderLoaded()
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']})
  try {
    act(() => { sync.refresh!(); sync.refresh!(); sync.refresh!() })
    await advance(1499)
    expect(count()).toBe(before)
    await advance(1)
    expect(count()).toBe(before + 1)
    await advance(3000)
    expect(count()).toBe(before + 1)
  } finally {
    vi.useRealTimers()
  }
})

it('does not starve the refresh while sync keeps acknowledging', async () => {
  const {before, count} = await renderLoaded()
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']})
  try {
    for (let i = 0; i < 10; i++) {
      act(() => { sync.refresh!() })
      await advance(250)
    }
    expect(count()).toBe(before + 1)
    await advance(500)
    expect(count()).toBe(before + 2)
    await advance(1000)
    expect(count()).toBe(before + 2)
  } finally {
    vi.useRealTimers()
  }
})

it('cancels the pending window when the generation rotates', async () => {
  const {before, count} = await renderLoaded()
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']})
  try {
    act(() => { sync.refresh!() })
    await advance(100)
    expect(count()).toBe(before)
    act(() => { sync.refresh!('generation') })
    await advance(0)
    // How many requests the reset itself makes depends on which screens
    // read the list. None may follow from the window it cancelled.
    const settled = count()
    expect(settled).toBeGreaterThan(before)
    await advance(1400)
    expect(count()).toBe(settled)
    await advance(1700)
    expect(count()).toBe(settled)
  } finally {
    vi.useRealTimers()
  }
})

it('clears a generation reset error after a successful retry',async () => {
  render(app)
  await screen.findByRole('heading',{name:'No feeds, no news.'})
  vi.mocked(clearOffline).mockRejectedValueOnce(new Error('Cache temporarily unavailable'))
  act(() => sync.refresh!('generation'))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent','Cache temporarily unavailable Retry')
  const failedAttempts = vi.mocked(clearOffline).mock.calls.length
  fireEvent.click(screen.getByRole('button',{name:'Retry'}))
  await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  expect(clearOffline).toHaveBeenCalledTimes(failedAttempts + 1)
  await screen.findByRole('heading',{name:'No feeds, no news.'})
})

// The front page has its data, whatever an empty page says.
const frontLoaded = () => waitFor(() => expect(app.props.client.getQueryData(['front',1,'daily'])).toBeDefined())

it('drops cached entry and content queries when the generation rotates',async () => {
  render(app)
  await frontLoaded()
  const client = app.props.client
  client.setQueryData(['entry',1,99],{id:99,title:'Stale article'})
  client.setQueryData(['content',99,'system',34,'serif'],{url:'/content/stale'})
  act(() => sync.refresh!('generation'))
  await waitFor(() => expect(client.getQueryData(['entry',1,99])).toBeUndefined())
  expect(client.getQueryData(['content',99,'system',34,'serif'])).toBeUndefined()
})

it('does not let a remounted front page adopt pre-rotation query data',async () => {
  render(app)
  await frontLoaded()
  const client = app.props.client
  const stale = {...emptyFrontPage,revision:'stale-revision'}
  client.setQueryData(['front',1,'daily'],stale)
  // The refetch after the rotation never lands, so any data the remounted
  // front page shows must come from the cache, not from the network.
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/front-page?period=daily') return new Promise(() => {})
    return fallback(path, options)
  })
  act(() => sync.refresh!('generation'))
  await waitFor(() => expect(vi.mocked(clearOffline).mock.calls.length).toBeGreaterThan(0))
  await waitFor(() => expect(client.getQueryData(['front',1,'daily'])).not.toEqual(stale))
})

it('closes a front-page reader when the generation rotates',async () => {
  history.replaceState(null,'','/front/articles/7')
  render(app)
  await screen.findByText('Notification article')
  expect(location.pathname).toBe('/front/articles/7')
  act(() => sync.refresh!('generation'))
  await waitFor(() => expect(location.pathname).toBe('/front'))
})

it('signs out locally when the server already ended the session',async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/session/logout') throw new RequestError(401,'Unauthorized')
    return fallback(path, options)
  })
  render(app)
  await screen.findByRole('button',{name:'Sign out'})
  fireEvent.click(screen.getByRole('button',{name:'Sign out'}))
  expect(await screen.findByRole('button',{name:'Sign in'})).toBeTruthy()
  expect(localStorage.getItem('earnest.csrf')).toBeNull()
})

it('stays signed in and says so when the session cannot be ended',async () => {
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/session/logout') throw new Error('Earnest could not be reached.')
    return fallback(path, options)
  })
  render(app)
  await screen.findByRole('button',{name:'Sign out'})
  fireEvent.click(screen.getByRole('button',{name:'Sign out'}))
  expect(await screen.findByText(/could not be reached/)).toBeTruthy()
  expect(screen.queryByRole('button',{name:'Sign in'})).toBeNull()
})

it('does not hijack navigation made while a notification was loading',async () => {
  let resolveNotification: (value: {entry_ids: number[]}) => void = () => {}
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/notifications/42') return new Promise(resolve => {resolveNotification = resolve})
    if (path === '/v1/entries/7') return {id:7,title:'Notification article'}
    return fallback(path, options)
  })
  history.replaceState(null,'','/?notification=42')
  render(app)
  await screen.findByRole('button',{name:'Sign out'})
  await waitFor(() => expect(vi.mocked(request).mock.calls.some(([path]) => path === '/v1/notifications/42')).toBe(true))
  fireEvent.click(screen.getByRole('link',{name:'Later'}))
  expect(location.pathname).toBe('/later')
  await act(async () => {
    resolveNotification({entry_ids:[7]})
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
  })
  expect(location.pathname).toBe('/later')
})

it('retries cache clearing after sign-out without repeating session revocation',async () => {
  render(app)
  await screen.findByRole('button',{name:'Sign out'})
  let revocations = 0
  const fallback = vi.mocked(request).getMockImplementation()!
  vi.mocked(request).mockImplementation(async (path, options) => {
    if (path === '/v1/session/logout' && ++revocations > 1) throw new Error('Session already revoked')
    return fallback(path, options)
  })
  vi.mocked(clearOffline).mockRejectedValueOnce(new Error('Could not clear offline copies'))
  fireEvent.click(screen.getByRole('button',{name:'Sign out'}))
  await screen.findByText('Could not clear offline copies')
  expect(vi.mocked(request).mock.calls.filter(([path]) => path === '/v1/session/logout')).toHaveLength(1)
  expect(localStorage.getItem('earnest.csrf')).toBe('test-session')
  fireEvent.click(screen.getByRole('button',{name:'Sign out'}))
  await waitFor(() => expect(screen.getByRole('button',{name:'Sign in'})).toBeTruthy())
  expect(vi.mocked(request).mock.calls.filter(([path]) => path === '/v1/session/logout')).toHaveLength(1)
})

it('keeps the mobile top bar free of an empty heading on a river list',async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({matches: query.includes('1099'), addEventListener: vi.fn(), removeEventListener: vi.fn()}))
  try {
    history.replaceState(null,'','/articles')
    render(app)
    await waitFor(() => expect(document.querySelector('.topbar')).toBeTruthy())
    expect(document.querySelector('h1.topbar-title')).toBeNull()
    expect(document.querySelector('.topbar-title')?.tagName).toBe('SPAN')
  } finally {
    vi.unstubAllGlobals()
  }
})

it('ignores key repeat for the open article shortcuts',async () => {
  history.replaceState(null,'','/front/articles/7')
  render(app)
  await screen.findByText('Notification article')
  sync.act.mockClear()
  fireEvent.keyDown(document.body,{key:'u',repeat:true})
  fireEvent.keyDown(document.body,{key:'u',repeat:true})
  fireEvent.keyDown(document.body,{key:'c',repeat:true})
  expect(sync.act).not.toHaveBeenCalled()
  expect(location.pathname).toBe('/front/articles/7')
  fireEvent.keyDown(document.body,{key:'u'})
  await waitFor(() => expect(sync.act).toHaveBeenCalledWith(expect.objectContaining({id:7}),'seen','unseen','explicit'))
})
