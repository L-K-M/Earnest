import {useSyncExternalStore} from 'react'
import type {FrontPeriod} from './front'

// The colophon is a device-local display choice, like the last-visit
// timestamp: one key per browser, no account data leaves the device. Absence
// of the key means shown, so a reader who never thinks about it gets the
// paper's last word. When storage is blocked (private mode, denied cookies)
// the choice lives in memory instead and lasts for the visit, as the comment
// on setColophonShown promises; a storage event from another tab clears the
// in-memory copy so the shared truth wins.
const KEY = 'earnest.colophon'
const CHANGED = 'earnest-colophon-changed'
let memoryShown: boolean | null = null

function subscribe(refresh: () => void) {
  const onStorage = () => {
    memoryShown = null
    refresh()
  }
  window.addEventListener('storage', onStorage)
  window.addEventListener(CHANGED, refresh)
  return () => {
    window.removeEventListener('storage', onStorage)
    window.removeEventListener(CHANGED, refresh)
  }
}

function readShown(): boolean {
  try {
    const stored = localStorage.getItem(KEY)
    if (stored !== null) return stored !== 'hidden'
  } catch { /* Storage is blocked; fall through to the in-memory choice. */ }
  return memoryShown ?? true
}

export function useColophonShown(): boolean {
  return useSyncExternalStore(subscribe, readShown, () => true)
}

export function setColophonShown(shown: boolean): void {
  memoryShown = shown
  try {
    if (shown) localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, 'hidden')
  } catch { /* Storage can be disabled; the choice then lasts for this visit. */ }
  window.dispatchEvent(new Event(CHANGED))
}

// The typeface line names the choice as the reader sees it in Settings. The
// front page honours the same choice (data-font on .front), so the claim is
// true on the paper, not only in the reader.
export const TYPEFACE_NAME = {serif: 'Serif', sans: 'Sans serif', dyslexic: 'the dyslexia-friendly face'} as const

// A colophon says how the paper was made, not how much of it there is. Every
// clause is true and known on the client: the edition and the hour it was
// set (the server's selection time), the typeface the reader chose, that it
// was set on their own server, and that the edition is drawn from their feeds
// alone. Counters are deliberately absent: a colophon is not a dashboard.
export function colophonLines(period: FrontPeriod, setAt: string, typeface: keyof typeof TYPEFACE_NAME): string[] {
  const edition = period === 'weekly' ? 'This week’s edition' : 'Today’s edition'
  const at = new Date(setAt)
  const hour = Number.isNaN(at.getTime()) ? '' : at.toLocaleTimeString(undefined, {hour: 'numeric', minute: '2-digit'})
  const first = hour ? `${edition}, set at ${hour} on your own server.` : `${edition}, set on your own server.`
  return [first, `Set in ${TYPEFACE_NAME[typeface]}, drawn from your feeds alone.`]
}
