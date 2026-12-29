// The session cookie is HttpOnly; the matching CSRF token is shared by tabs.
const csrfKey = 'earnest.csrf'
export function setCSRF(token: string): void { sessionStorage.setItem(csrfKey, token); localStorage.setItem(csrfKey, token) }

export class RequestError extends Error {
  constructor(public readonly status: number, message: string) { super(message) }
}

// Earnest ends a session with its own problem document. Each such answer is
// announced, so the app returns to sign-in in one place. Another server's 401
// (a captive portal, a proxy) is an ordinary error, and a refused sign-in
// answers the form: no session has ended.
export const SESSION_ENDED = 'earnest:session-ended'

function sessionEnded(path: string, response: Response): boolean {
  if (response.status !== 401 || !(response.headers.get('Content-Type') ?? '').includes('application/problem+json')) return false
  try {
    const url = new URL(path, window.location.href)
    return url.origin === window.location.origin && url.pathname.startsWith('/v1/') && url.pathname !== '/v1/session/login'
  } catch {
    return false
  }
}

async function fetchResponse(path: string, options: RequestInit = {}): Promise<Response> {
  const headers = new Headers(options.headers)
  const method = options.method ?? 'GET'
  if (!['GET', 'HEAD', 'OPTIONS'].includes(method.toUpperCase())) {
    const token = localStorage.getItem(csrfKey) ?? sessionStorage.getItem(csrfKey)
    if (token) headers.set('X-CSRF-Token', token)
  }
  if (typeof options.body === 'string' && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const response = await fetch(path, {...options, headers, credentials: 'same-origin'})
  if (!response.ok) {
    let detail = `Request failed (${response.status}).`
    try {
      const problem = await response.json() as {detail?: string; title?: string}
      detail = problem.detail || problem.title || detail
    } catch { /* A proxy may return plain text instead of a problem document. */ }
    if (sessionEnded(path, response)) window.dispatchEvent(new Event(SESSION_ENDED))
    throw new RequestError(response.status, detail)
  }
  return response
}

// Sync decodes integer literals losslessly; the ordinary UI rejects unsafe IDs.
export async function requestText(path: string, options: RequestInit = {}): Promise<string> {
  return (await fetchResponse(path, options)).text()
}

export async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetchResponse(path, options)
  if (response.status === 204) return undefined as T
  if (!(response.headers.get('Content-Type') ?? '').includes('json')) return await response.text() as T
  return JSON.parse(await response.text(), (_key: string, value: unknown) => {
    // Refuse rounded IDs before they can address the wrong article or register.
    if (typeof value === 'number' && Number.isInteger(value) && !Number.isSafeInteger(value)) throw new Error('The server returned an integer outside this browser’s supported range.')
    return value
  }) as T
}
