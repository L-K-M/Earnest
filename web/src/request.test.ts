// @vitest-environment jsdom
import {afterEach, expect, it, vi} from 'vitest'
import {request, RequestError, setCSRF, SESSION_ENDED} from './request'
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear(); sessionStorage.clear() })
it('sends the matching CSRF token on mutations and preserves XML uploads', async () => {
  setCSRF('session-secret')
  const fetcher = vi.fn().mockResolvedValue(new Response('{}', {headers:{'Content-Type':'application/json'}}))
  vi.stubGlobal('fetch', fetcher)
  await request('/v1/opml:import', {method:'POST', body:'<opml/>', headers:{'Content-Type':'application/xml'}})
  const options = fetcher.mock.calls[0][1] as RequestInit
  expect(new Headers(options.headers).get('X-CSRF-Token')).toBe('session-secret')
  expect(new Headers(options.headers).get('Content-Type')).toBe('application/xml')
  expect(options.credentials).toBe('same-origin')
})
it('keeps status codes for rebootstrap and presents plain problem details', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"detail":"Cursor expired. Bootstrap again."}', {status:410, headers:{'Content-Type':'application/problem+json'}})))
  await expect(request('/v1/changes')).rejects.toEqual(new RequestError(410, 'Cursor expired. Bootstrap again.'))
})
it('refuses rounded identifiers before an action can target another item', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"id":9007199254740993}', {headers:{'Content-Type':'application/json'}})))
  await expect(request('/v1/entries')).rejects.toThrow('integer outside')
})
it('announces the session\'s end for Earnest\'s own 401 and for nothing else', async () => {
  const ended = vi.fn()
  window.addEventListener(SESSION_ENDED, ended)
  const refused = () => new Response('{"title":"Unauthorized","status":401}', {status:401, headers:{'Content-Type':'application/problem+json'}})
  try {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(refused()))
    await expect(request('/v1/entries')).rejects.toEqual(new RequestError(401, 'Unauthorized'))
    expect(ended).toHaveBeenCalledTimes(1)
    // Another server's 401, such as a captive portal's, ends nothing.
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('<html>Sign in to the network</html>', {status:401, headers:{'Content-Type':'text/html'}})))
    await expect(request('/v1/entries')).rejects.toEqual(new RequestError(401, 'Request failed (401).'))
    expect(ended).toHaveBeenCalledTimes(1)
    // A refused sign-in answers the form; no session has ended.
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(refused()))
    await expect(request('/v1/session/login', {method:'POST', body:'{}'})).rejects.toEqual(new RequestError(401, 'Unauthorized'))
    expect(ended).toHaveBeenCalledTimes(1)
  } finally { window.removeEventListener(SESSION_ENDED, ended) }
})
