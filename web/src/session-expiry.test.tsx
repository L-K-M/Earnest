// @vitest-environment jsdom
// The session ends while Earnest is open: the server answers 401 to the next
// request. The real request layer runs here against a fake fetch, so the
// test covers the whole path from the response to the sign-in form.
import {useState, type ReactElement, type ReactNode} from 'react'
import {afterEach,beforeAll,beforeEach,expect,it,vi} from 'vitest'
import {act,cleanup,configure,fireEvent,render,screen,waitFor} from '@testing-library/react'
import type {QueryClient} from '@tanstack/react-query'
import {defaultSettings} from './Settings'
import type {FrontPage} from './front'

// The whole app starts here, which takes more than a second on a busy machine.
configure({asyncUtilTimeout: 5_000})

const sync = vi.hoisted(() => ({refresh:null as null | ((reason?: 'generation') => void), act:vi.fn()}))
let app!: ReactElement<{client: QueryClient}>
vi.mock('react-dom/client',() => ({createRoot:() => ({render:(node:ReactNode) => {app=node as typeof app}})}))
vi.mock('./offline/Offline',() => ({OfflineStatus:() => null,useOnline:() => true,registerOffline:vi.fn().mockResolvedValue(undefined),clearOffline:vi.fn().mockResolvedValue(undefined)}))
vi.mock('./syncBridge',() => ({useReaderSync:(_identity:unknown,refresh:NonNullable<typeof sync.refresh>) => {
  useState(() => {sync.refresh = refresh})
  return {state:(entry: {state: unknown}) => entry.state,act:sync.act,retry:vi.fn(),ready:true,status:'Reading actions synced.',error:''}
}}))

const emptyFrontPage: FrontPage = {
  period: 'daily', revision: 'empty', sections: [],
  window_start: '2026-12-01T12:00:00Z', window_end: '2026-12-02T12:00:00Z',
  selected_at: '2026-12-02T12:00:00Z',
}
const SESSION_ENDED = 'Your session ended. Sign in to continue where you left off.'

// How the server answers from now on: normally, with Earnest's own 401 (the
// session is gone), or with another server's 401 (a proxy or a captive
// portal that knows nothing about sessions).
let server: 'ok' | 'ended' | 'proxy' | 'offline'
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), {status, headers: {'Content-Type': 'application/json'}})
const unauthorized = () => new Response(JSON.stringify({type: '/problems/unauthorized', title: 'Unauthorized', status: 401}), {status: 401, headers: {'Content-Type': 'application/problem+json'}})
const proxy = () => new Response('<html>Sign in to the network</html>', {status: 401, headers: {'Content-Type': 'text/html'}})

function answer(path: string): Response {
  if (server === 'offline') throw new TypeError('Failed to fetch')
  if (server === 'proxy') return proxy()
  if (path === '/v1/session/login') { server = 'ok'; return json({csrf_token: 'again'}) }
  if (server === 'ended') return unauthorized()
  if (path === '/v1/me') return json({user_id: 1, principal_id: 1})
  if (path === '/v1/settings') return json({...defaultSettings, rev: 1})
  if (path === '/v1/front-page?period=daily') return json(emptyFrontPage)
  if (path === '/v1/pipeline') return json({ask: 'disabled'})
  // One feed: an account without any gets another empty page.
  if (path === '/v1/subscriptions') return json([{id: 8, title: 'Harbour Notes', url: 'https://example.test/feed', deleted: false}])
  return json([])
}

beforeEach(() => {
  server = 'ok'
  localStorage.setItem('earnest.csrf', 'test-session')
  vi.stubGlobal('fetch', vi.fn(async (input: string | URL | Request) => { const url = new URL(String(input), 'http://localhost'); return answer(url.pathname + url.search) }))
  app.props.client.clear()
})
beforeAll(async () => { await import('./main') })
afterEach(() => {cleanup(); app.props.client.clear(); localStorage.clear(); sessionStorage.clear(); history.replaceState(null, '', '/'); vi.unstubAllGlobals(); vi.clearAllMocks()})

async function signInAgain() {
  fireEvent.change(screen.getByLabelText('Username'), {target: {value: 'reader'}})
  fireEvent.change(screen.getByLabelText('Password'), {target: {value: 'password'}})
  fireEvent.click(screen.getByRole('button', {name: 'Sign in'}))
}

it('returns to sign-in when the server ends the session, and comes back to the same page', async () => {
  history.replaceState(null, '', '/front')
  render(app)
  await screen.findByRole('heading', {name: 'No stories in this window'})
  expect(screen.getByRole('button', {name: 'Sign out'})).toBeTruthy()

  // The next read finds the session gone.
  server = 'ended'
  await act(async () => { await app.props.client.refetchQueries({queryKey: ['front']}) })

  expect(await screen.findByRole('button', {name: 'Sign in'})).toBeTruthy()
  expect(screen.getByText(SESSION_ENDED)).toBeTruthy()
  expect(screen.queryByRole('button', {name: 'Sign out'})).toBeNull()
  // Nothing of the reader's is revoked or cleared, and the address stays so
  // signing in again lands where they were.
  expect(fetch).not.toHaveBeenCalledWith('/v1/session/logout', expect.anything())
  expect(location.pathname).toBe('/front')
  expect(localStorage.getItem('earnest.csrf')).toBeNull()
  expect(screen.queryByText(/unauthorized/i)).toBeNull()

  await signInAgain()
  await screen.findByRole('heading', {name: 'No stories in this window'})
  await waitFor(() => expect(screen.getByRole('button', {name: 'Sign out'})).toBeTruthy())
  expect(screen.queryByText(SESSION_ENDED)).toBeNull()
})

it.each(['proxy', 'offline'] as const)('keeps the session after a %s failure', async failure => {
  history.replaceState(null, '', '/front')
  render(app)
  await screen.findByRole('heading', {name: 'No stories in this window'})
  server = failure
  await act(async () => { await app.props.client.refetchQueries({queryKey: ['front']}) })
  // More than one part of the page may report its failed request.
  expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
  expect(screen.queryByRole('button', {name: 'Sign in'})).toBeNull()
  expect(screen.getByRole('button', {name: 'Sign out'})).toBeTruthy()
  expect(screen.queryByText(SESSION_ENDED)).toBeNull()
  expect(localStorage.getItem('earnest.csrf')).toBe('test-session')
})

it('does not call a deliberate sign-out an ended session', async () => {
  history.replaceState(null, '', '/front')
  render(app)
  await screen.findByRole('heading', {name: 'No stories in this window'})
  server = 'ended'
  fireEvent.click(screen.getByRole('button', {name: 'Sign out'}))
  expect(await screen.findByRole('button', {name: 'Sign in'})).toBeTruthy()
  expect(screen.queryByText(SESSION_ENDED)).toBeNull()
  // Signing out still starts the next account at the front page.
  expect(location.pathname).toBe('/')
})

it('offers plain sign-in when a saved session is already gone on arrival', async () => {
  server = 'ended'
  history.replaceState(null, '', '/later')
  render(app)
  expect(await screen.findByRole('button', {name: 'Sign in'})).toBeTruthy()
  expect(screen.queryByText(SESSION_ENDED)).toBeNull()
  expect(screen.queryByText(/Checking your session/)).toBeNull()
})
