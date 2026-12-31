import {useEffect, useLayoutEffect, useRef, useState} from 'react'
import {loadPlace, normalizeAnchor, savePlace, type ReadingAnchor} from './readingPlace'

// The article page reports its height and forwards keys pressed while focus
// is inside it (frameScript in internal/web/content.go). Sizing the frame to
// the article leaves one scroller, the reading pane, so Space, Page Down and
// the arrow keys move through the whole article wherever focus is. Until the
// page reports, the frame keeps the pane's height and scrolls on its own.
//
// The page also anchors the character at the top of the reading pane and
// reports how far it moved when the article grows or reflows (a late image,
// a rotated phone), so the pane can follow the words without a jump. The
// same anchor is stored on this device per article and resolved in a fresh
// frame to restore the place after a close, reload or typography change.

// A cap, so a misbehaving page cannot demand an absurd layout.
const MAX_FRAME_HEIGHT = 1_000_000
const MAX_SHIFT = 1_000_000
const MAX_RESTORE_Y = 1_000_000_000
const LINE_STEP = 40
// Space and Page Down keep a little of the previous screen in view, as
// browsers do.
const PAGE_FRACTION = 0.875
// How long the reader rests before asking the frame which character is at
// the top and storing it with the place.
const ANCHOR_DELAY_MS = 120

export type ScrollMove = {by: number} | {to: 'top' | 'bottom'}

export function scrollMove(key: string, shift: boolean, page: number): ScrollMove | null {
  const step = Math.max(LINE_STEP, Math.round(page * PAGE_FRACTION))
  switch (key) {
  case ' ': return {by: shift ? -step : step}
  case 'PageDown': return {by: step}
  case 'PageUp': return {by: -step}
  case 'ArrowDown': return {by: LINE_STEP}
  case 'ArrowUp': return {by: -LINE_STEP}
  case 'Home': return {to: 'top'}
  case 'End': return {to: 'bottom'}
  default: return null
  }
}

// The keys frameScript forwards: its scroll keys, single characters and
// Escape. Nothing else reaches the app's shortcuts.
const SCROLL_KEYS = new Set([' ', 'PageDown', 'PageUp', 'Home', 'End', 'ArrowDown', 'ArrowUp'])

function forwardedKey(key: string): boolean {
  return key.length === 1 || key === 'Escape' || SCROLL_KEYS.has(key)
}

function freshToken(): string {
  // randomUUID needs a secure context and a current browser; the sync layer
  // needs the same, but a fallback keeps the reader rendering where only
  // this API is missing (Chrome before 92).
  return typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
}

export type FrameMessage =
  | {earnest: 'height'; height: number; shift?: number}
  | {earnest: 'key'; key: string; shift: boolean; repeat: boolean}
  | {earnest: 'anchor'; id: number; anchor: ReadingAnchor | null}
  | {earnest: 'restored'; id: number; y: number | null}

// Validates a message from the article page. Anything unexpected is ignored.
// The nonce binds the message to the document the frame was pointed at: the
// page echoes it from frameScript's closure, so a message from an earlier
// article, another window, or a page that is not the one this component
// asked for carries the wrong token and is dropped.
export function frameMessage(data: unknown, nonce: string): FrameMessage | null {
  if (!nonce || !data || typeof data !== 'object') return null
  const value = data as Record<string, unknown>
  if (value.nonce !== nonce) return null
  if (value.earnest === 'height' && typeof value.height === 'number' && Number.isFinite(value.height) && value.height >= 0) {
    const message: FrameMessage = {earnest: 'height', height: Math.min(Math.ceil(value.height), MAX_FRAME_HEIGHT)}
    if (typeof value.shift === 'number' && Number.isFinite(value.shift) && Math.abs(value.shift) <= MAX_SHIFT && value.shift !== 0) message.shift = value.shift
    return message
  }
  if (value.earnest === 'key' && typeof value.key === 'string' && forwardedKey(value.key)) {
    return {earnest: 'key', key: value.key, shift: value.shift === true, repeat: value.repeat === true}
  }
  if (typeof value.id === 'number' && Number.isInteger(value.id) && value.id >= 0) {
    if (value.earnest === 'anchor') {
      if (value.anchor === null) return {earnest: 'anchor', id: value.id, anchor: null}
      const anchor = normalizeAnchor(value.anchor)
      return anchor ? {earnest: 'anchor', id: value.id, anchor} : null
    }
    if (value.earnest === 'restored') {
      if (value.y === null) return {earnest: 'restored', id: value.id, y: null}
      if (typeof value.y === 'number' && Number.isFinite(value.y) && Math.abs(value.y) <= MAX_RESTORE_Y) {
        return {earnest: 'restored', id: value.id, y: value.y}
      }
    }
  }
  return null
}

export function ArticleFrame({src, entryID, userID = 0}: {src: string; entryID?: number; userID?: number}) {
  const frame = useRef<HTMLIFrameElement>(null)
  const [sized, setSized] = useState<{nonce: string; height: number} | null>(null)
  const [loaded, setLoaded] = useState('')
  const [tracked, setTracked] = useState('')
  const [layoutTick, setLayoutTick] = useState(0)
  // A fresh token per article, echoed by the page it loads, held in state
  // rather than a memo: the token is load-bearing and a memo cache may be
  // discarded without a prop change. The height is kept with the load that
  // measured it: a new article starts unsized until its own page reports.
  const [load, setLoad] = useState(() => ({src, nonce: freshToken()}))
  if (load.src !== src) setLoad({src, nonce: freshToken()})
  const nonce = load.nonce
  const url = new URL(src, window.location.href)
  url.searchParams.set('frame_nonce', nonce)
  const framed = url.href
  // The height belongs to the load that measured it, not just the address:
  // a later visit to the same article starts unsized like any other load.
  const height = sized && sized.nonce === nonce ? sized.height : null
  const canPlace = entryID !== undefined && entryID > 0 && userID > 0
  const pendingShift = useRef(0)
  const pendingTop = useRef<number | null>(null)
  const currentTop = useRef(0)
  const restoreStarted = useRef('')
  const restoreWait = useRef<{nonce: string; id: number; top: number} | null>(null)
  const anchorWait = useRef<{nonce: string; id: number; top: number} | null>(null)
  const requestID = useRef(0)
  const lastSaved = useRef<{top: number; hasAnchor: boolean} | null>(null)

  useEffect(() => {
    function receive(event: MessageEvent) {
      const node = frame.current
      // The sandboxed page has an opaque origin ("null"), so its window, not
      // its origin, identifies it.
      if (!node || event.source === null || event.source !== node.contentWindow) return
      const message = frameMessage(event.data, nonce)
      if (!message) return
      if (message.earnest === 'height') {
        setSized({nonce, height: message.height})
        if (message.shift !== undefined) pendingShift.current += message.shift
        if (canPlace && restoreStarted.current !== nonce) {
          restoreStarted.current = nonce
          const place = entryID !== undefined ? loadPlace(userID, entryID) : undefined
          if (place?.anchor && node.contentWindow) {
            const id = ++requestID.current
            restoreWait.current = {nonce, id, top: place.top}
            node.contentWindow.postMessage({earnest: 'restore', id, anchor: place.anchor}, '*')
          } else {
            if (place) pendingTop.current = place.top
            setTracked(nonce)
            setLayoutTick(tick => tick + 1)
          }
        }
        return
      }
      if (message.earnest === 'key') {
        const pane = node.closest<HTMLElement>('.reader-scroll')
        const move = pane ? scrollMove(message.key, message.shift, pane.clientHeight) : null
        if (pane && move) {
          if ('by' in move) {
            // A Space that cannot scroll any further down goes on to the app's
            // shortcuts as if pressed beside the frame, so one more press at
            // the end of an article opens the next one. Every other key, and
            // Space anywhere else, keeps scrolling inside the pane.
            const atEnd = move.by > 0 && pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 2
            if (message.key !== ' ' || !atEnd) {
              pane.scrollBy({top: move.by})
              return
            }
          } else {
            pane.scrollTo({top: move.to === 'top' ? 0 : pane.scrollHeight})
            return
          }
        }
        // Other keys reach the app's shortcuts as if pressed beside the frame.
        // The page forwards only keys pressed without Ctrl, Alt or Meta (Shift
        // aside), so a modified key never arrives here as a bare one.
        node.dispatchEvent(new KeyboardEvent('keydown', {key: message.key, shiftKey: message.shift, repeat: message.repeat, bubbles: true, cancelable: true}))
        return
      }
      if (message.earnest === 'anchor') {
        const wait = anchorWait.current
        if (!wait || wait.nonce !== nonce || wait.id !== message.id) return
        anchorWait.current = null
        if (!canPlace || entryID === undefined) return
        savePlace(userID, entryID, wait.top, message.anchor)
        lastSaved.current = {top: wait.top, hasAnchor: message.anchor !== null}
        return
      }
      const wait = restoreWait.current
      if (!wait || wait.nonce !== nonce || wait.id !== message.id) return
      restoreWait.current = null
      let target = wait.top
      if (message.y !== null) {
        const pane = node.closest<HTMLElement>('.reader-scroll')
        if (pane) {
          const frameTop = pane.scrollTop + (node.getBoundingClientRect().top - pane.getBoundingClientRect().top)
          target = frameTop + message.y
        }
      }
      pendingTop.current = target
      setTracked(nonce)
      setLayoutTick(tick => tick + 1)
    }
    window.addEventListener('message', receive)
    return () => {
      window.removeEventListener('message', receive)
      restoreWait.current = null
      anchorWait.current = null
    }
  }, [src, nonce, entryID, userID, canPlace])

  // Apply the frame's height and its anchored shift, or a restored place, in
  // the same layout pass that commits the new frame height.
  useLayoutEffect(() => {
    const node = frame.current
    const pane = node?.closest<HTMLElement>('.reader-scroll')
    if (!node || !pane) return
    if (pendingShift.current !== 0) {
      const shift = pendingShift.current
      pendingShift.current = 0
      const max = Math.max(0, pane.scrollHeight - pane.clientHeight)
      pane.scrollTop = Math.min(max, Math.max(0, pane.scrollTop + shift))
    }
    if (pendingTop.current !== null) {
      const target = pendingTop.current
      pendingTop.current = null
      const max = Math.max(0, pane.scrollHeight - pane.clientHeight)
      pane.scrollTop = Math.min(max, Math.max(0, target))
    }
    currentTop.current = Math.round(pane.scrollTop)
  }, [sized, layoutTick])

  // Once the place is restored, follow the pane: tell the frame which line
  // is at the top so it can anchor it, and store the top and the anchor when
  // scrolling rests.
  useLayoutEffect(() => {
    if (!canPlace || entryID === undefined || tracked !== nonce) return
    const node = frame.current
    const pane = node?.closest<HTMLElement>('.reader-scroll')
    if (!node || !pane) return
    const stored = loadPlace(userID, entryID)
    lastSaved.current = {top: currentTop.current, hasAnchor: Boolean(stored?.anchor)}
    let raf = 0
    let timer = 0
    let disposed = false
    const post = (data: Record<string, unknown>) => {
      if (!disposed) node.contentWindow?.postMessage(data, '*')
    }
    const sendView = () => {
      raf = 0
      if (disposed) return
      const y = pane.getBoundingClientRect().top - node.getBoundingClientRect().top
      post({earnest: 'view', y})
    }
    const rememberTop = () => {
      const previous = lastSaved.current
      if (previous && previous.top === currentTop.current) return
      savePlace(userID, entryID, currentTop.current, null)
      lastSaved.current = {top: currentTop.current, hasAnchor: false}
    }
    const requestAnchor = () => {
      timer = 0
      if (disposed) return
      const id = ++requestID.current
      anchorWait.current = {nonce, id, top: currentTop.current}
      post({earnest: 'anchor', id})
    }
    const onScroll = () => {
      currentTop.current = Math.round(pane.scrollTop)
      if (!raf) raf = window.requestAnimationFrame(sendView)
      window.clearTimeout(timer)
      anchorWait.current = null
      timer = window.setTimeout(requestAnchor, ANCHOR_DELAY_MS)
    }
    const onPageHide = () => {
      window.clearTimeout(timer)
      rememberTop()
    }
    pane.addEventListener('scroll', onScroll, {passive: true})
    window.addEventListener('pagehide', onPageHide)
    sendView()
    timer = window.setTimeout(requestAnchor, ANCHOR_DELAY_MS)
    return () => {
      disposed = true
      window.clearTimeout(timer)
      if (raf) window.cancelAnimationFrame(raf)
      pane.removeEventListener('scroll', onScroll)
      window.removeEventListener('pagehide', onPageHide)
      anchorWait.current = null
      rememberTop()
    }
  }, [canPlace, entryID, userID, tracked, nonce])

  // Do not paint the browser's blank (often white) document between articles.
  // The nonce-authenticated height report arrives once the themed page has
  // laid out. Load also reveals network error pages that cannot report back.
  // A new node per load prevents a late load event revealing the next blank.
  const ready = height !== null || loaded === nonce
  return <iframe key={nonce} ref={frame} title="Article body" src={framed} sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox" onLoad={() => setLoaded(nonce)} aria-busy={!ready} style={{height: height ?? undefined, visibility: ready ? 'visible' : 'hidden'}} />
}
