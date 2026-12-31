import {useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent} from 'react'
import {useInfiniteQuery, useQuery} from '@tanstack/react-query'
import {useVirtualizer} from '@tanstack/react-virtual'
import {emptyCopy} from './copy'
import {entryQuery, originalURL, isMarkUnreadShortcut, orderEntries, retainUnreadEntries, shortcutsAllowed, viewKey, type Entry, type EntryState, type ReaderActions, type Subscription, type View} from './reader'
import {request} from './request'
import {TodayAgents, SessionChanges} from './agents/Surfaces'
import {Edition} from './pipeline/Pipeline'
import {usePipeline} from './search/pipeline'
import {Icon} from './Icon'
import {EntryThumbnail, FeedIcon} from './EntryMedia'
import {longDate, shortAge} from './format'
import {viewHref} from './routes'
import {Link, whenPresent} from './router'
import {explainHealth} from './feeds'
import {articleMenu} from './menus'
import {MENU_ATTRIBUTE, type MenuItem} from './ContextMenu'
import {TideLine, tideLineEnabled, useTideBoundary} from './TideLine'

type ClusterGroup = {entry: Entry; cluster_id?: number; also_in: number}
type Page = {entries: Entry[]; next_cursor?: string; groups?: ClusterGroup[]}
type PageParam = string | undefined
type OpenMode = 'push' | 'replace'
export type SessionSummary = {done: number; later: number; kept: number; seen: number}
const seenWriteInterval = 600
const SKELETON_ROWS = 7
const EMPTY_ENTRIES: Entry[] = []

// Passive position writes retry after a failure with this backoff, so a long
// outage cannot cost a write per tick. The floor sits above one interval so a
// failure skips at least a tick before the next attempt.
const POSITION_RETRY_MIN_MS = seenWriteInterval * 2
const POSITION_RETRY_MAX_MS = 30_000

// Done and Later are shown on the row; the read state is carried by weight
// and a dot, and spelled out for screen readers.
function shelfLabel(state: EntryState): string {
  if (state.shelf.value === 'done') return 'Done'
  if (state.shelf.value === 'later') return 'Later'
  return ''
}

// Each list explains its own emptiness. Wit is reserved for the river.
function emptyLine(view: View): string {
  switch (view.kind) {
  case 'all': return 'No articles yet. Everything your feeds publish collects here, newest first.'
  case 'later': return 'Nothing waiting for later. Press s on an article to put it here.'
  case 'kept': return 'Nothing kept yet. Press f on an article to keep it for good.'
  case 'done': return 'Nothing marked Done yet.'
  case 'edition': return 'This week’s river is empty. Feeds with the This week cadence collect here.'
  case 'label': return 'No articles carry this label yet.'
  case 'feed': return 'Nothing new from this feed.'
  case 'folder': return 'Nothing new in this folder.'
  default: return emptyCopy()
  }
}

function newTabClick(event: ReactMouseEvent): boolean {
  return event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey
}

export function River({view, subscriptions, actions, selected, onSelect, onOpen, onMenu, onKeptPick, shortcuts, counts, summary, onNewestLoaded, unreadOnly = false, onUnreadOnlyChange, reading = false, since = '1970-01-01T00:00:00Z', sessionStart = '1970-01-01T00:00:00Z'}: {since?:string; sessionStart?:string; onNewestLoaded?: (seq: number) => void; view: View; subscriptions: Subscription[]; actions: ReaderActions; selected: Entry | null; onSelect: (entry: Entry) => void; onOpen: (entry: Entry, mode?: OpenMode) => void; onMenu?: (event: ReactMouseEvent<HTMLElement>, entry: Entry, items: MenuItem[]) => void; onKeptPick?: () => void; shortcuts: boolean; counts: boolean; summary: SessionSummary; unreadOnly?: boolean; onUnreadOnlyChange?: (value: boolean) => void; reading?: boolean}) {
  const pipeline = usePipeline()
  const key = viewKey(view)
  const scroller = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const headingID = useId()
  const [scrollMargin, setScrollMargin] = useState(0)
  const heading = useRef<HTMLHeadingElement>(null)
  const pending = useRef(new Map<number, {entry: Entry; seenRev: number; seenChoices: number | undefined}>())
  const focusNext = useRef<number | null>(null)
  const [error, setError] = useState('')
  const [cluster, setCluster] = useState(false)
  const position = useQuery({queryKey: ['position', key], queryFn: ({signal}) => request<{seq: number}>(`/v1/positions/${encodeURIComponent(key)}`, {signal})})
  // Positions still sync reading progress, but never bound the article list.
  // Each visit starts at the newest page and loads older pages below it.
  const canFilterUnread = !['later', 'kept', 'done'].includes(view.kind)
  const filterUnread = unreadOnly && canFilterUnread
  const list = useInfiniteQuery({
    queryKey: ['river', key, 'newest', cluster, filterUnread],
    initialPageParam: undefined as PageParam,
    queryFn: ({pageParam, signal}) => {
      const query = entryQuery(view, cluster ? 'cluster' : undefined)
      if (filterUnread) query.set('unread_only', 'true')
      if (pageParam) query.set('cursor', pageParam)
      return request<Page>(`/v1/entries?${query}`, {signal})
    },
    getNextPageParam: (last): PageParam => last.next_cursor || undefined,
    // Switching back to a cached filter must fetch changes since its last use.
    refetchOnMount: 'always', refetchOnWindowFocus: false, staleTime: 0,
  })
  const pages = list.data?.pages
  const loaded = useMemo(() => pages ? pages.flatMap(page => page.entries) : EMPTY_ENTRIES, [pages])
  // Membership belongs to this mounted parent list, not to the open article,
  // a sync revision, or a fetched page. Grouped and flat lists keep their own
  // representatives so retaining rows cannot undo "One per story". Switching
  // visibility deliberately starts a new snapshot without remounting the list
  // (which would lose focus, grouping and queued user-open read intents).
  const [admission, setAdmitted] = useState<{unread: boolean; flat: Entry[]; clustered: Entry[]; groups: ClusterGroup[]}>({unread: filterUnread, flat: [], clustered: [], groups: []})
  const admitted = useMemo(() => admission.unread === filterUnread ? admission : {unread: filterUnread, flat: [], clustered: [], groups: []}, [admission, filterUnread])
  const representation = cluster ? 'clustered' : 'flat'
  // Re-check tombstones on every render: a sync deletion can arrive without
  // changing the loaded pages or this component's props.
  const retained = filterUnread ? retainUnreadEntries(admitted[representation], loaded, actions.state, actions.deleted) : admitted[representation]
  const groupById = useMemo(() => {
    const map = new Map<number, ClusterGroup>((filterUnread ? admitted.groups : []).map(group => [group.entry.id, group]))
    for (const page of pages ?? []) {
      for (const group of page.groups ?? []) map.set(group.entry.id, group)
    }
    return map
  }, [filterUnread, admitted.groups, pages])
  const rememberedGroups = useMemo(() => [...groupById.values()], [groupById])
  const groupsChanged = filterUnread && (rememberedGroups.length !== admitted.groups.length || rememberedGroups.some((group, index) => group !== admitted.groups[index]))
  if (admitted !== admission || retained !== admitted[representation] || groupsChanged) setAdmitted({...admitted, [representation]: retained, groups: rememberedGroups})
  const viewKind = view.kind
  const candidates = filterUnread ? retained : loaded
  const entries = useMemo(() => {
    let selected = candidates
    if (cluster && filterUnread) {
      const represented = new Set<number>()
      selected = candidates.filter(entry => {
        const id = groupById.get(entry.id)?.cluster_id
        if (!id) return true
        // A read representative stays the representative for this visit, even
        // if a later server response chooses another unread member of the same
        // story.
        if (represented.has(id)) return false
        represented.add(id)
        return true
      })
    }
    return orderEntries(selected, {kind: viewKind} as View, subscriptions)
  }, [cluster, filterUnread, candidates, groupById, viewKind, subscriptions])

  // The tide line: one quiet rule between what came since the last visit
  // and what was there before. Frozen per list, so it never moves mid-read.
  const tideId = useTideBoundary(entries, since, sessionStart, `${key}|${filterUnread}|${cluster}`, tideLineEnabled(view.kind))
  async function reload() {
    const result = await list.refetch()
    if (!result.isSuccess || !filterUnread) return
    const fresh = retainUnreadEntries([], result.data.pages.flatMap(page => page.entries), actionsRef.current.state, actionsRef.current.deleted)
    setAdmitted({unread: filterUnread, flat: [], clustered: [], groups: result.data.pages.flatMap(page => page.groups ?? []), [representation]: fresh})
  }
  const clusterInfo = useMemo(() => new Map(rememberedGroups.map(group => [group.entry.id, group.also_in])), [rememberedGroups])
  const subscriptionByID = useMemo(() => new Map(subscriptions.map(sub => [sub.id, sub])), [subscriptions])
  // Rows are measured (measureElement on each row) so long titles, blurbs and
  // zoomed text are never clipped; estimateSize is only the pre-measure guess.
  // eslint-disable-next-line react-hooks/incompatible-library -- Virtual owns mutable scroll measurements; this app does not use React Compiler.
  const virtual = useVirtualizer({count: entries.length, getScrollElement: () => scroller.current, estimateSize: () => 76, overscan: 6, scrollMargin, getItemKey: index => entries[index].id})
  // The Today panel sits above the list inside the scroller, so the list's own
  // top is offset from the scroller's content origin. The virtualizer needs
  // that offset as scrollMargin to report row positions in scroller
  // coordinates so row transforms line up.
  const measureScrollMargin = useCallback(() => {
    const root = scroller.current
    const element = listRef.current
    if (!root || !element) return
    setScrollMargin(element.getBoundingClientRect().top - root.getBoundingClientRect().top + root.scrollTop)
  }, [])
  useEffect(() => {
    measureScrollMargin()
    const root = scroller.current
    const element = listRef.current
    if (typeof ResizeObserver === 'undefined' || !root || !element) return
    const observer = new ResizeObserver(measureScrollMargin)
    observer.observe(element)
    const panel = root.firstElementChild
    if (panel && panel !== element) observer.observe(panel)
    return () => observer.disconnect()
  }, [measureScrollMargin])
  const visible = virtual.getVirtualItems()
  const actionsRef = useRef(actions)
  useEffect(() => { actionsRef.current = actions }, [actions])
  const entriesRef = useRef(entries)
  useEffect(() => { entriesRef.current = entries }, [entries])
  // Report the newest loaded entry so the palette's "Mark the rest read" never
  // marks past what this view has shown. A ref keeps the parent's inline
  // callback from re-running the effect on every render.
  const newestLoaded = useMemo(() => entries.reduce((max, entry) => Math.max(max, entry.seq), 0), [entries])
  const onNewestLoadedRef = useRef(onNewestLoaded)
  useEffect(() => { onNewestLoadedRef.current = onNewestLoaded }, [onNewestLoaded])
  useEffect(() => { onNewestLoadedRef.current?.(newestLoaded) }, [newestLoaded])
  // Passive progress only ever advances the resume position: a row that
  // becomes due after a further row was already saved must not drag "where
  // you left off" backwards, and a failed write retries with backoff instead
  // of being lost or hammered out. The high-water state is per view: it
  // resets when the view key changes, then the fetched position reseeds it.
  const targetSeq = useRef(0)
  const resumeSeq = useRef(0)
  const positionReady = useRef(false)
  const pendingSeq = useRef<number | null>(null)
  const retryDelay = useRef(0)
  const retryAfter = useRef(0)
  useEffect(() => {
    targetSeq.current = 0
    resumeSeq.current = 0
    pendingSeq.current = null
    retryDelay.current = 0
    retryAfter.current = 0
  }, [key])
  useEffect(() => {
    // Loading articles does not wait for this read. Position writes do, so
    // reading an older row cannot overwrite a higher saved position.
    positionReady.current = position.isSuccess
    if (position.data) resumeSeq.current = Math.max(resumeSeq.current, position.data.seq)
  }, [position.data, position.isSuccess])
  // A newly chosen list takes focus at its heading, unless an article is
  // opening alongside it (the reader takes focus then).
  const readingRef = useRef(reading)
  useEffect(() => { readingRef.current = reading }, [reading])
  // A frame later, so a closing dialog (the palette) restores its own focus
  // first and the new list still ends up with it.
  useEffect(() => {
    if (readingRef.current) return
    const frame = window.requestAnimationFrame(() => heading.current?.focus({preventScroll: true}))
    return () => window.cancelAnimationFrame(frame)
  }, [key])

  // Keyboard movement inside the list carries focus with the selection; the
  // target row may need a frame to render after scrollToIndex.
  useEffect(() => {
    const id = focusNext.current
    if (id === null) return
    return whenPresent(() => listRef.current?.querySelector<HTMLElement>(`[data-entry="${id}"] .entry`), row => {
      focusNext.current = null
      row.focus({preventScroll: true})
    }, 10)
  })

  // Only a user's open action queues an automatic read, never rendering or
  // fetching. Deduplicate outstanding writes, but allow a later user open
  // after an explicit unread, even from another client.
  useEffect(() => {
    const inFlight = new Set<number>()
    const timer = window.setInterval(() => {
      const due = [...pending.current].flatMap(([id, intent]) => {
        // A filter switch may omit an opened article from its first page.
        // Keep the user's intent, but never write against a known tombstone.
        const entry = entriesRef.current.find(entry => entry.id === id) ?? intent.entry
        if (entry.deleted || actionsRef.current.deleted?.(entry)) {
          pending.current.delete(id)
          return []
        }
        return [{entry, intent}]
      })
      for (const {entry, intent} of due) {
        if (inFlight.has(entry.id)) continue
        const state = actionsRef.current.state(entry).seen
        const chosenSince = actionsRef.current.seenChoices?.(entry) !== intent.seenChoices
        if (chosenSince || state.rev !== intent.seenRev || state.value === 'seen') {
          pending.current.delete(entry.id)
          continue
        }
        inFlight.add(entry.id)
        void actionsRef.current.act(entry, 'seen', 'seen', 'passive').then(() => {
          if (pending.current.get(entry.id) === intent) pending.current.delete(entry.id)
          setError('')
        }).catch(error => {
          if (pending.current.get(entry.id) === intent && actionsRef.current.state(entry).seen.rev !== intent.seenRev) pending.current.delete(entry.id)
          setError(error instanceof Error ? error.message : 'Could not save reading progress.')
        }).finally(() => inFlight.delete(entry.id))
      }
      const reached = due.reduce((max, {entry}) => Math.max(max, entry.seq), targetSeq.current)
      targetSeq.current = reached
      if (positionReady.current && reached > resumeSeq.current && pendingSeq.current === null && Date.now() >= retryAfter.current) {
        pendingSeq.current = reached
        void request(`/v1/positions/${encodeURIComponent(key)}`, {method: 'PUT', body: JSON.stringify({seq: reached, op_id: crypto.randomUUID()})})
          .then(() => { resumeSeq.current = Math.max(resumeSeq.current, reached); retryDelay.current = 0 })
          .catch(error => {
            // Back off instead of retrying every tick through a long outage.
            retryDelay.current = Math.min(Math.max(retryDelay.current * 2, POSITION_RETRY_MIN_MS), POSITION_RETRY_MAX_MS)
            retryAfter.current = Date.now() + retryDelay.current
            setError(error instanceof Error ? error.message : 'Could not save position.')
          })
          .finally(() => { pendingSeq.current = null })
      }
    }, seenWriteInterval)
    return () => window.clearInterval(timer)
  }, [key])

  const queueSeen = useCallback((entry: Entry) => {
    pending.current.set(entry.id, {entry, seenRev: actionsRef.current.state(entry).seen.rev, seenChoices: actionsRef.current.seenChoices?.(entry)})
  }, [])

  const open = useCallback((entry: Entry, mode?: OpenMode) => {
    queueSeen(entry)
    onOpen(entry, mode)
  }, [onOpen, queueSeen])

  // A row's menu offers what its shortcuts do. As with "m", a deliberate read
  // or unread replaces the row's queued passive seen.
  function rowMenu(event: ReactMouseEvent<HTMLElement>, entry: Entry) {
    const original = originalURL(entry)
    onMenu?.(event, entry, articleMenu(actions.state(entry), {
      open: () => open(entry),
      openTab: () => { window.open(viewHref({kind: view.kind, id: view.id}, entry.id), '_blank', 'noopener') },
      openOriginal: () => { if (original) window.open(original, '_blank', 'noopener,noreferrer') },
      act: (register, value) => {
        if (register === 'seen') pending.current.delete(entry.id)
        return actions.act(entry, register, value)
      },
    }, Boolean(original)))
  }

  // move selects the row at `index`; in reading mode it opens it in place.
  const move = useCallback((index: number, from: number, focus: boolean) => {
    const target = entries[index]
    if (!target) return
    onSelect(target)
    virtual.scrollToIndex(index, {align: 'auto'})
    if (focus) focusNext.current = target.id
    if (reading && from !== index) open(target, 'replace')
  }, [entries, onSelect, virtual, reading, open])

  // Moving down from the last loaded article loads the next page first, so
  // keyboard reading does not stop at the page boundary. The move finishes
  // once the new rows render; it follows the article, not its index, in case
  // a refresh adds newer rows above meanwhile. No further page, a failed
  // load, or a selection that moved elsewhere meanwhile drops it.
  const continuation = useRef<{after: number; focus: boolean; pages: number} | null>(null)
  const {hasNextPage, isFetching, isError, fetchNextPage} = list
  const pageCount = list.data?.pages.length ?? 0
  const advancePastEnd = useCallback((index: number, focus: boolean): boolean => {
    if (index < 0 || index !== entries.length - 1 || !hasNextPage) return false
    continuation.current = {after: entries[index].id, focus, pages: pageCount}
    if (!isFetching) void fetchNextPage({cancelRefetch: false})
    return true
  }, [entries, hasNextPage, isFetching, fetchNextPage, pageCount])
  useEffect(() => {
    const pending = continuation.current
    if (!pending) return
    if (selected?.id !== pending.after) {
      continuation.current = null
      return
    }
    const index = entries.findIndex(entry => entry.id === pending.after)
    if (index >= 0 && index < entries.length - 1) {
      continuation.current = null
      move(index + 1, index, pending.focus)
    } else if (index < 0 || pageCount > pending.pages || (!isFetching && (!hasNextPage || isError))) {
      continuation.current = null
    } else if (!isFetching) {
      // A refresh superseded the page request. Continue from its new cursor.
      void fetchNextPage({cancelRefetch: false})
    }
  }, [entries, selected, move, hasNextPage, isFetching, isError, fetchNextPage, pageCount])

  const keyboardState = useRef({entries, selected, shortcuts, open, move, actions, reading, advancePastEnd})
  useLayoutEffect(() => {
    keyboardState.current = {entries, selected, shortcuts, open, move, actions, reading, advancePastEnd}
  })

  useEffect(() => {
    function keyboard(event: KeyboardEvent) {
      const {entries, selected, shortcuts, open, move, actions, reading, advancePastEnd} = keyboardState.current
      if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey || !shortcutsAllowed(event.target, shortcuts)) return
      // A held key repeats keydown. Only movement may repeat, so one press
      // cannot toggle an action several times before the state settles.
      if (event.repeat && event.key !== 'j' && event.key !== 'k') return
      // An empty list has no end to start from; j and k are no-ops too.
      if (entries.length === 0) return
      const index = entries.findIndex(entry => entry.id === selected?.id)
      // j and k can start from nothing by choosing an end of the list. Every
      // other single-key action needs a selected row: acting on the first
      // article just because none was selected marks or opens the wrong one.
      if (index < 0 && event.key !== 'j' && event.key !== 'k') return
      const entry = index < 0 ? undefined : entries[index]
      if (!entry && index >= 0) return
      if (event.key === 'j' || event.key === 'k') {
        event.preventDefault()
        const inList = event.target instanceof Node && Boolean(scroller.current?.contains(event.target))
        if (event.key === 'j' && advancePastEnd(index, inList)) return
        const next = index < 0 ? (event.key === 'j' ? 0 : entries.length - 1) : Math.max(0, Math.min(entries.length - 1, index + (event.key === 'j' ? 1 : -1)))
        move(next, index, inList)
        return
      }
      if (!entry) return
      // Space scrolls the article being read. Pressed when the reading pane
      // cannot scroll any further, it goes on to the next article instead:
      // one more press at the end, never an automatic jump. A Space pressed
      // inside the article frame reaches here only when the frame could not
      // scroll it (ArticleFrame passes that one on); any other Space keeps
      // its native scroll. A held key repeats, and a repeat must not run
      // through articles, so repeats are ignored.
      if (event.key === ' ' && reading && !event.shiftKey && !event.repeat) {
        const pane = document.querySelector<HTMLElement>('.reader-scroll')
        const frame = pane?.querySelector<HTMLElement>('.article-body iframe')
        // Only an article whose frame has reported its height can be at its
        // end; while the body is still loading, a Space must never open the
        // next article without anyone having seen this one.
        const atEnd = pane !== null && Boolean(frame?.style.height) && pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 2
        const inControl = event.target instanceof Element && Boolean(event.target.closest('button, a, summary, label, input, textarea, select, audio, video, [contenteditable]'))
        if (atEnd && !inControl) {
          event.preventDefault()
          if (advancePastEnd(index, false)) return
          move(Math.min(entries.length - 1, index + 1), index, false)
        }
        return
      }
      // n goes on to the next unread article, skipping what was already
      // read. It stops at the end of the loaded list rather than wrapping
      // around, so a press never opens something unexpected.
      if (event.key === 'n' && !event.repeat) {
        let next = -1
        for (let at = index + 1; at < entries.length; at++) {
          const state = actions.state(entries[at])
          if (state.seen.value !== 'seen' && state.shelf.value !== 'done') { next = at; break }
        }
        if (next < 0) return
        event.preventDefault()
        const inList = event.target instanceof Node && Boolean(scroller.current?.contains(event.target))
        move(next, index, inList)
        return
      }
      // Enter belongs to whatever control has focus (a link, a button, the
      // summary of a brief); it opens the selection only from plain content.
      if (event.key === 'o' || event.key === 'Enter') { if (event.key === 'Enter' && event.target instanceof Element && event.target.closest('button, a, summary, label, [role="option"]')) return; event.preventDefault(); open(entry); return }
      if (event.key === 'v') {
        const original = originalURL(entry)
        if (!original) return
        event.preventDefault()
        window.open(original, '_blank', 'noopener,noreferrer')
        return
      }
      const state = actions.state(entry)
      // When the reader is open, App handles u and Shift+U for the displayed article.
      const markUnread = event.key === 'm' || (!reading && isMarkUnreadShortcut(event))
      const action = event.key === 'e' ? ['shelf', 'done'] as const : event.key === 's' ? ['shelf', state.shelf.value === 'later' ? 'none' : 'later'] as const : event.key === 'f' ? ['kept', state.kept.value !== true] as const : markUnread ? ['seen', 'unseen'] as const : null
      if (action) { event.preventDefault(); if (action[0] === 'seen') pending.current.delete(entry.id); void actions.act(entry, action[0], action[1]).catch(error => setError(error instanceof Error ? error.message : 'Could not save action.')) }
    }
    window.addEventListener('keydown', keyboard)
    return () => window.removeEventListener('keydown', keyboard)
  }, [])

  // Arrow keys work in the list whether or not single-key shortcuts are on.
  function listKeys(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.ctrlKey || event.metaKey || event.altKey || !entries.length) return
    const index = entries.findIndex(entry => entry.id === selected?.id)
    if (event.key === 'ArrowDown' && advancePastEnd(index, true)) {
      event.preventDefault()
      return
    }
    const next = event.key === 'ArrowDown' ? Math.min(entries.length - 1, index + 1)
      : event.key === 'ArrowUp' ? Math.max(0, index < 0 ? 0 : index - 1)
      : event.key === 'Home' ? 0
      : event.key === 'End' ? entries.length - 1
      : null
    if (next === null) return
    event.preventDefault()
    move(next, index, true)
  }

  const unread = useMemo(() => counts ? entries.reduce((total, entry) => { const state = actions.state(entry); return total + Number(state.seen.value === 'unseen' && state.shelf.value !== 'done') }, 0) : 0, [counts, entries, actions])
  const loading = list.isPending
  const failure = error || position.error?.message || list.error?.message
  const feed = view.kind === 'feed' && view.id !== undefined ? subscriptionByID.get(view.id) : undefined
  const feedProblem = feed ? explainHealth(feed.health) : null
  const rowsShown = new Set(visible.map(row => entries[row.index]?.id))
  const tabStop = selected && rowsShown.has(selected.id) ? selected.id : entries[visible[0]?.index ?? 0]?.id
  return <section className="river" aria-label="Articles">
    <header className="pane-header">
      <div className="pane-heading">
        <h2 ref={heading} id={headingID} tabIndex={-1}>{view.title}</h2>
        <button type="button" className="icon-button" title="Refresh articles" disabled={!list.isSuccess || list.isRefetching} onClick={() => {void reload()}}><Icon name="refresh" /><span className="sr-only">Refresh articles</span></button>
      </div>
      <div className="pane-tools">
        {canFilterUnread && onUnreadOnlyChange && <div className="article-visibility" role="group" aria-label="Article visibility">
          <button type="button" className="quiet small" aria-pressed={!filterUnread} onClick={() => onUnreadOnlyChange(false)}>Show all</button>
          <button type="button" className="quiet small" aria-pressed={filterUnread} onClick={() => onUnreadOnlyChange(true)}>Show only unread</button>
        </div>}
        <button type="button" className="quiet small toggle" aria-pressed={cluster} disabled={!list.isSuccess || list.isFetching} onClick={() => setCluster(value => !value)}><Icon name="stack" size={16} />One per story</button>
        {view.kind === 'feed' && <Link className="pane-link" to={`/feeds#subscription-${view.id}`}>Feed settings</Link>}
        {counts && list.isSuccess && <p className="pane-count">{unread} unread in loaded {cluster ? 'stories' : 'articles'}</p>}
      </div>
    </header>
    {feedProblem && <p className="banner inline" role="status"><strong>Failing:</strong> {feedProblem} <Link to={`/feeds#subscription-${view.id}`}>Fix it in feed settings</Link></p>}
    {failure && <p role="alert" className="banner problem inline">{failure} <button type="button" onClick={() => { setError(''); void (position.isError ? position.refetch() : reload()) }}>Try again</button></p>}
    {view.kind === 'edition' && <Edition onOpen={onOpen}/>}
    <div className="river-scroll" ref={scroller} onKeyDown={listKeys} tabIndex={-1} aria-label="Article list" aria-busy={loading || undefined}>
      {view.kind === 'today' && <TodayAgents since={since} onOpen={onOpen}/>}
      {loading && <div className="skeleton-rows" aria-hidden="true">{Array.from({length: SKELETON_ROWS}, (_, index) => <div key={index} className="skeleton-row"><div className="skeleton line" /><div className="skeleton line short" /></div>)}</div>}
      {loading && <p role="status" className="sr-only">Loading articles…</p>}
      <div ref={listRef} className="virtual-list" style={{height: virtual.getTotalSize()}} role="list" aria-labelledby={headingID}>
        {visible.map(row => {
          const entry = entries[row.index]
          const state = actions.state(entry)
          const subscription = subscriptionByID.get(entry.subscription_id)
          const source = subscription?.title || 'Feed'
          const group = view.kind === 'edition' && (row.index === 0 || entries[row.index - 1].subscription_id !== entry.subscription_id)
          const alsoIn = clusterInfo.get(entry.id) ?? 0
          const isUnread = state.seen.value !== 'seen' && state.shelf.value !== 'done'
          const shelf = shelfLabel(state)
          const date = entry.published_at || entry.first_seen_at
          // Position in the set keeps screen-reader users oriented in a
          // virtualized list. The size is only stated once the list is
          // complete; while another page can load the total is unknown, so
          // the attribute stays off rather than understating the set.
          return <div className="virtual-row" key={entry.id} role="listitem" aria-posinset={row.index + 1} aria-setsize={list.hasNextPage ? undefined : entries.length} data-entry={entry.id} data-index={row.index} ref={virtual.measureElement} style={{transform: `translateY(${row.start - virtual.options.scrollMargin}px)`}}>
            {group && <h3 className="feed-group">{source}</h3>}
            {entry.id === tideId && <TideLine />}
            <a className="entry" href={viewHref({kind: view.kind, id: view.id}, entry.id)} tabIndex={entry.id === tabStop ? 0 : -1} data-unread={isUnread || undefined} data-selected={selected?.id === entry.id || undefined} aria-current={reading && selected?.id === entry.id ? 'page' : undefined} onFocus={() => onSelect(entry)} onClick={event => { if (newTabClick(event)) return; event.preventDefault(); open(entry) }} onContextMenu={onMenu ? event => rowMenu(event, entry) : undefined} {...(onMenu ? {[MENU_ATTRIBUTE]: ''} : {})}>
              <span className="entry-body">
              <span className="entry-title" data-title={entry.title || 'Untitled'}>{isUnread && <span className="unread-dot" aria-hidden="true" />}<span className="entry-title-text">{entry.title || 'Untitled'}</span></span>
              {pipeline.status.blurb === 'enabled' && entry.blurb && <span className="entry-blurb">{entry.blurb}</span>}
              <span className="entry-meta"><FeedIcon subscription={subscription} title={source} /><span className="entry-source">{source}{shelf && ` · ${shelf}`}{state.kept.value === true ? ' · Kept' : ''}{cluster && alsoIn > 0 ? ` · also in ${alsoIn}` : ''}{isUnread && <span className="sr-only"> · Unread</span>}</span>{date && <time dateTime={date} title={longDate(date)}>{shortAge(date)}</time>}</span>
              </span>
              {entry.thumbnail_url && <EntryThumbnail src={entry.thumbnail_url} />}
            </a>
          </div>
        })}
      </div>
      {list.hasNextPage && <p className="more-row"><button type="button" disabled={list.isFetchingNextPage} onClick={() => { void list.fetchNextPage() }}>{list.isFetchingNextPage ? 'Loading more…' : 'More articles'}</button></p>}
      {list.isSuccess && !list.hasNextPage && <section className="session-end" aria-label="Session end">
        <h3>{entries.length ? 'That is everything in this view.' : emptyLine(view)}</h3>
        {(summary.seen + summary.done + summary.later + summary.kept > 0) && <p>Your choices this session: {summary.seen} marked read, {summary.done} Done, {summary.later} Later, {summary.kept} Kept. Sync status shows any actions still waiting.</p>}
        <SessionChanges since={sessionStart}/>
        {/* The reread pick is offered only when the local copy holds a kept
            article: a button that answers "nothing kept" is a small
            disappointment at the end of a list. The empty Kept view already
            says how to keep one. The pick itself happens where the sync copy
            and the open path live, so it works offline. */}
        {view.kind !== 'kept' && onKeptPick && (actions.keptCandidates?.().length ?? 0) > 0 && <p><button type="button" className="quiet small" onClick={onKeptPick}>One from your Kept shelf</button></p>}
        {entries.length > 0 && <p className="muted">You can leave the rest here.</p>}
      </section>}
    </div>
  </section>
}
