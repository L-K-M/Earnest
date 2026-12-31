import {useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent} from 'react'
import {useQuery} from '@tanstack/react-query'
import {isMarkUnreadShortcut, originalURL, shortcutsAllowed, type Entry, type ReaderActions, type Register, type Subscription, type Value} from './reader'
import {request} from './request'
import {frontHref, type FrontPeriod} from './routes'
import {Link} from './router'
import {Icon} from './Icon'
import {longDate, longDay, shortAge, updatedLabel} from './format'
import {FRONT_WINDOWS, newStoryCount, storyRead, type FrontPage as FrontPageData, type FrontStory} from './front'
import {loadFrontPage, saveFrontPage, type StoredFrontPage} from './front-store'
import {useOnline} from './offline/Offline'
import {TodayAgents, SessionChanges} from './agents/Surfaces'
import {Colophon} from './Colophon'
import type {ReadingSettings} from './Settings'

// The server owns ranking and selection. The client keeps the visit's order
// until the reader asks for the newer revision the background fetch found.
const BACKGROUND_REFRESH_MS = 30_000
// Keys the front page's keyboard handling reacts to; every other keydown,
// including browser media and named keys, falls through untouched.
const KEYS = new Set(['j', 'k', 'o', 'Enter', 'e', 's', 'f', 'm', 'u', 'U', 'v'])

function FrontImage({src}: {src?: string}) {
  const [broken, setBroken] = useState(false)
  if (!src || broken) return null
  return <img className="front-image" src={src} alt="" loading="lazy" decoding="async" onError={() => setBroken(true)} />
}

function StorySummary({story, onOpen}: {story: FrontStory; onOpen: (entry: Entry) => void}) {
  const [citations, setCitations] = useState(false)
  const summary = story.summary
  if (!summary) return null
  const claims = summary.claims ?? []
  const passages = claims.flatMap(claim => claim.citations ?? [])
  return <div className="front-summary">
    {claims.map((claim, index) => <p className="front-claim" key={index}>{claim.text}</p>)}
    <p className="front-provenance"><span>Summary of linked coverage</span>{summary.model ? <> · <span>{summary.model}</span></> : null}{summary.prompt_version ? <> · prompt <span>{summary.prompt_version}</span></> : null} · <time dateTime={summary.generated_at}>{longDate(summary.generated_at)}</time></p>
    {summary.excerpt_notice && <p className="front-notice">{summary.excerpt_notice}</p>}
    {passages.length > 0 && <div className="front-citations">
      <button type="button" className="quiet small" aria-expanded={citations} onClick={() => setCitations(value => !value)}>Citations</button>
      {citations && <ul className="front-passages">
        {passages.map((citation, index) => <li key={index}>
          <span className="muted">{citation.verified ? 'Verified citation' : 'Citation not found in the article'}</span>
          {(citation.passages ?? []).map((passage, passageIndex) => {
            const target = (story.coverage ?? []).find(item => item.entry.id === citation.entry_id)
            return target
              ? <button type="button" className="front-passage" key={passageIndex} onClick={() => onOpen(target.entry)}>{passage}</button>
              : <p className="front-passage" key={passageIndex}>{passage}</p>
          })}
        </li>)}
      </ul>}
    </div>}
  </div>
}

function Story({story: original, period, lead, actions, expanded, onToggleCoverage, onOpen, onSelect}: {
  story: FrontStory
  period: FrontPeriod
  lead: boolean
  actions: ReaderActions
  expanded: boolean
  onToggleCoverage: (storyID: string) => void
  onOpen: (entry: Entry) => void
  onSelect: (entry: Entry) => void
}) {
  const deleted = (entry: Entry) => entry.deleted || actions.deleted?.(entry) === true
  const originalCoverage = original.coverage ?? []
  const coverage = originalCoverage.filter(item => !deleted(item.entry))
  // A deleted representative must not take the story down while other coverage
  // survives; the newest visible member becomes the headline link.
  const representative = coverage.find(item => item.entry.id === original.entry.id) ?? coverage[0]
  if (!representative) return null
  const sameOriginal = representative.entry.id === original.entry.id
  const live = new Set(coverage.map(item => item.entry.id))
  const story: FrontStory = {...original, coverage,
    source_title: sameOriginal ? original.source_title : representative.source_title,
    published_at: sameOriginal ? original.published_at : representative.entry.published_at || representative.entry.first_seen_at,
    feed_count: coverage.length === originalCoverage.length ? original.feed_count : new Set(coverage.map(item => item.entry.feed_id)).size,
    image_url: sameOriginal ? original.image_url : undefined,
    excerpt: sameOriginal ? original.excerpt : '',
    summary: original.summary?.claims?.every(claim => (claim.citations ?? []).every(citation => live.has(citation.entry_id))) ? original.summary : undefined,
  }
  const others = coverage.filter(item => item.entry.id !== representative.entry.id)
  const entry = representative.entry
  const title = entry.title || 'Untitled'
  const read = storyRead({...story, coverage}, actions.state)
  function open(event: ReactMouseEvent<HTMLAnchorElement>) {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    onOpen(entry)
  }
  return <article className={`front-story${lead ? ' lead' : ''}`} data-story={story.id} data-entry={entry.id}>
    {story.image_url && <FrontImage key={story.image_url} src={story.image_url} />}
    <div className="front-story-body">
      <h3 className="front-headline"><a href={frontHref(period, entry.id)} onClick={open} onFocus={() => onSelect(entry)}>{title}</a></h3>
      <p className="front-meta">
        <span className="front-source">{story.source_title}</span>
        <time dateTime={story.published_at} title={longDate(story.published_at)}>{shortAge(story.published_at)}</time>
        {story.feed_count > 1 && <span>Covered by {story.feed_count} feeds</span>}
        {read && <span className="front-read"><Icon name="check" size={14} /> Read</span>}
      </p>
      {story.summary && (story.summary.claims?.length ?? 0) > 0 ? <StorySummary story={story} onOpen={onOpen} />
        : story.excerpt ? <p className="front-excerpt">{story.excerpt}</p>
        : <p className="muted front-no-text">No summary or excerpt is available.</p>}
      {others.length > 0 && <div className="front-coverage">
        <button type="button" className="quiet small" aria-expanded={expanded} aria-label={`Other sources for ${title}`} onClick={() => onToggleCoverage(story.id)}>
          <Icon name="stack" size={16} />{expanded ? 'Hide other sources' : `Other sources (${others.length})`}
        </button>
        {expanded && <ul className="front-coverage-list">
          {others.map(item => <li key={item.entry.id}><a href={frontHref(period, item.entry.id)} onClick={event => {
            if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
            event.preventDefault()
            onOpen(item.entry)
          }}>{item.source_title} · {item.entry.title || 'Untitled'}</a></li>)}
        </ul>}
      </div>}
    </div>
  </article>
}

// An account without a single subscription has no window to match, so the
// usual "nothing matched" line would blame the wrong thing. The paper says
// what is actually missing and offers the two ways to give it sources.
function EmptyPaper() {
  return <div className="empty-state">
    <h2>No feeds, no news.</h2>
    <p>A paper needs sources. <Link to="/feeds#opml">Import an OPML file</Link> or <Link to="/feeds#subscribe">subscribe by address</Link>, and the first edition sets itself.</p>
  </div>
}

export function FrontPage({period, userID, actions, selected, onSelect, onOpen, since, sessionStart, font, shortcuts, reading}: {
  period: FrontPeriod
  userID: number
  actions: ReaderActions
  selected: Entry | null
  onSelect: (entry: Entry) => void
  onOpen: (entry: Entry, mode?: 'push' | 'replace') => void
  since: string
  sessionStart: string
  font: ReadingSettings['font']
  shortcuts: boolean
  reading: boolean
}) {
  const online = useOnline()
  const subscriptions = useQuery({queryKey: ['subscriptions'], queryFn: ({signal}) => request<Subscription[]>('/v1/subscriptions', {signal})})
  const noFeeds = subscriptions.isSuccess && (subscriptions.data ?? []).every(sub => sub.deleted)
  const [stored] = useState<StoredFrontPage | undefined>(() => loadFrontPage(userID, period))
  const [page, setPage] = useState<StoredFrontPage | undefined>(stored)
  const [available, setAvailable] = useState<FrontPageData | undefined>()
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  // Keyboard action failures surface here, as the river does; the next
  // successful save clears them.
  const [actionError, setActionError] = useState('')
  const heading = useRef<HTMLHeadingElement>(null)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const pageRevision = page?.page.revision
  const pageEmpty = !page || page.page.sections.every(section => (section.stories ?? []).length === 0)
  const query = useQuery({
    queryKey: ['front', userID, period],
    queryFn: ({signal}) => request<FrontPageData>(`/v1/front-page?period=${period}`, {signal}),
    staleTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: BACKGROUND_REFRESH_MS,
  })

  // A successful read replaces the visit's page only when it is the same
  // revision. A newer revision waits behind the explicit refresh offer,
  // unless the visit shows no stories: then there is no order to protect,
  // as on first run when the page loads before the first fetches land.
  useEffect(() => {
    const data = query.data
    if (!data) return
    const updatedAt = new Date().toISOString()
    if (!pageRevision || pageRevision === data.revision || pageEmpty) {
      const next = {page: data, updated_at: updatedAt}
      // The visit's page changes only here or through the explicit refresh.
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setPage(next)
      setAvailable(undefined)
      saveFrontPage(userID, period, data, updatedAt)
      return
    }
    setAvailable(data)
    saveFrontPage(userID, period, data, updatedAt)
  }, [query.data, pageRevision, pageEmpty, userID, period])

  const sections = useMemo(() => {
    const visible = (story: FrontStory) => (story.coverage ?? []).some(item => !item.entry.deleted && !actions.deleted?.(item.entry))
    return (page?.page.sections ?? []).map(section => ({
      name: section.name,
      stories: (section.stories ?? []).filter(visible),
    })).filter(section => section.stories.length > 0)
  }, [page, actions])
  const leadID = sections[0]?.stories[0]?.id
  // How many stories the waiting edition has that this page does not show,
  // said beside the refresh offer so the reader can judge whether to take it.
  const newCount = useMemo(() => available && page ? newStoryCount(page.page, available) : 0, [available, page])
  const loading = query.isPending && !page
  const error = query.error as Error | null
  const updatedAt = page?.updated_at

  function applyAvailable() {
    if (!available) return
    const next = {page: available, updated_at: new Date().toISOString()}
    setPage(next)
    setAvailable(undefined)
    saveFrontPage(userID, period, available, next.updated_at)
  }

  async function refresh() {
    if (available) { applyAvailable(); return }
    const result = await query.refetch()
    if (!mounted.current || !result.isSuccess || !result.data) return
    const next = {page: result.data, updated_at: new Date().toISOString()}
    setPage(next)
    setAvailable(undefined)
    saveFrontPage(userID, period, result.data, next.updated_at)
  }

  function toggleCoverage(storyID: string) {
    setExpanded(previous => {
      const next = new Set(previous)
      if (next.has(storyID)) next.delete(storyID)
      else next.add(storyID)
      return next
    })
  }

  // j and k move through the front page's stories like they do through a
  // river list, and o opens the selection; while an article is open, moving
  // opens the next story in place. Focus follows the selection so Enter
  // keeps working on the focused headline link. Refs keep the window
  // listener from re-binding on every render.
  // Movement follows stories, but actions apply to the source being read.
  // A secondary source can be open even when its coverage list is collapsed.
  const keyboardEntries = useMemo(() => {
    const map = new Map<number, {entry: Entry; storyID: string}>()
    for (const section of sections) for (const story of section.stories) {
      for (const {entry} of story.coverage ?? []) map.set(entry.id, {entry, storyID: story.id})
    }
    return map
  }, [sections])
  const selectedRef = useRef(selected)
  useEffect(() => { selectedRef.current = selected }, [selected])
  const onSelectRef = useRef(onSelect)
  useEffect(() => { onSelectRef.current = onSelect }, [onSelect])
  const onOpenRef = useRef(onOpen)
  useEffect(() => { onOpenRef.current = onOpen }, [onOpen])
  const readingRef = useRef(reading)
  useEffect(() => { readingRef.current = reading }, [reading])
  const actionsRef = useRef(actions)
  useEffect(() => { actionsRef.current = actions }, [actions])
  useEffect(() => {
    if (!shortcuts) return
    // A failed keyboard action is surfaced, not swallowed; the next save
    // that succeeds clears it.
    function save(entry: Entry, register: Register, value: Value) {
      void actionsRef.current.act(entry, register, value).then(() => setActionError('')).catch(error => {
        setActionError(error instanceof Error && error.message ? error.message : 'Could not save the change.')
      })
    }
    function keyboard(event: KeyboardEvent) {
      if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return
      if (!shortcutsAllowed(event.target, true)) return
      // A held key repeats keydown; movement keeps repeating, opening and
      // the action letters do not.
      if (event.repeat && event.key !== 'j' && event.key !== 'k') return
      const key = event.key
      // Media and other named keys belong to the browser, not to the paper.
      if (!KEYS.has(key)) return
      const selection = selectedRef.current ? keyboardEntries.get(selectedRef.current.id) : undefined
      if (key === 'j' || key === 'k') {
        const root = document.querySelector<HTMLElement>('.front')
        const articles = root ? [...root.querySelectorAll<HTMLElement>('.front-story')] : []
        if (!articles.length) return
        const current = selection ? articles.findIndex(article => article.dataset.story === selection.storyID) : -1
        const next = key === 'j' ? Math.min(articles.length - 1, current + 1) : current < 0 ? articles.length - 1 : Math.max(0, current - 1)
        const article = articles[next]
        const entry = keyboardEntries.get(Number(article.dataset.entry))?.entry
        if (!entry) return
        event.preventDefault()
        onSelectRef.current(entry)
        article.querySelector<HTMLElement>('.front-headline a')?.focus({preventScroll: true})
        article.scrollIntoView?.({block: 'nearest'})
        // App chooses push or replace from the route, as it does for the river.
        if (readingRef.current && current !== next) onOpenRef.current(entry)
        return
      }
      const entry = selection?.entry
      if (!entry || entry.deleted || actionsRef.current.deleted?.(entry)) return
      if (key === 'o' || key === 'Enter') {
        // Enter belongs to whatever control has focus; it opens the selection
        // only from plain content.
        if (key === 'Enter' && event.target instanceof Element && event.target.closest('button, a, summary, label, [role="option"]')) return
        event.preventDefault()
        onOpenRef.current(entry)
        return
      }
      if (key === 'v') {
        const original = originalURL(entry)
        if (!original) return
        event.preventDefault()
        window.open(original, '_blank', 'noopener,noreferrer')
        return
      }
      const marked = actionsRef.current.state(entry)
      // While an article is open the app handles u and Shift+U for the story
      // it displays, as in the river; m always marks the selection unread.
      const markUnread = key === 'm' || (!readingRef.current && isMarkUnreadShortcut(event))
      const action = key === 'e' ? ['shelf', 'done'] as const
        : key === 's' ? ['shelf', marked.shelf.value === 'later' ? 'none' : 'later'] as const
        : key === 'f' ? ['kept', marked.kept.value !== true] as const
        : markUnread ? ['seen', 'unseen'] as const : null
      if (!action) return
      event.preventDefault()
      save(entry, action[0], action[1])
    }
    window.addEventListener('keydown', keyboard)
    return () => window.removeEventListener('keydown', keyboard)
  }, [shortcuts, keyboardEntries])

  // Focus the masthead when the page first appears without an article open.
  useEffect(() => {
    if (selected) return
    const frame = window.requestAnimationFrame(() => heading.current?.focus({preventScroll: true}))
    return () => window.cancelAnimationFrame(frame)
  }, [selected])

  if (loading) return <section className="front" aria-label="Front page" aria-busy="true">
    <p role="status" className="sr-only">Loading the front page…</p>
    <div className="skeleton line title short" aria-hidden="true" />
    <div className="skeleton block" aria-hidden="true" />
    <div className="skeleton block" aria-hidden="true" />
  </section>

  if (!page) return <section className="front" aria-label="Front page">
    {error
      ? <div className="problem" role="alert"><h2>Front page did not load</h2><p>{error?.message ? `${error.message} ` : ''}Check your connection and try again.</p><p className="button-row"><button type="button" className="primary" onClick={() => {void query.refetch()}}>Try again</button></p></div>
      : noFeeds ? <EmptyPaper />
      : <div className="empty-state"><h2>No stories in this window</h2><p>New coverage appears as your feeds publish.</p></div>}
  </section>

  const data = page.page
  const dated = data.selected_at || data.window_end
  // The paper is set in the typeface the reader chose, as the reader is; the
  // colophon at its end says so, so the claim must be true on this page.
  return <section className="front" aria-label="Front page" data-font={font}>
    <header className="front-masthead">
      <div>
        <h2 ref={heading} tabIndex={-1} className="front-title">Front page</h2>
        <p className="front-date"><time dateTime={dated} title={longDate(dated)}>{longDay(dated)}</time></p>
      </div>
      <div className="front-tools">
        <p className="front-updated">Updated <time dateTime={updatedAt} title={longDate(updatedAt)}>{updatedLabel(updatedAt)}</time>{!online && <span className="front-offline"> · Offline</span>}</p>
        <button type="button" className={`quiet small${available ? ' front-refresh-waiting' : ''}`} onClick={refresh}><Icon name="refresh" size={16} />Refresh</button>
      </div>
      <nav className="front-tabs" aria-label="Front page window">
        {FRONT_WINDOWS.map(window => {
          const current = window.period === period
          return <Link key={window.period} aria-current={current ? 'page' : undefined} aria-label={`${window.name}, ${window.label}`} className={`front-tab${current ? ' current' : ''}`} to={frontHref(window.period)}>
            <span className="front-tab-name">{window.name}</span>
            <span className="front-tab-window">{window.label}</span>
          </Link>
        })}
      </nav>
      {/* One reserved status slot: "Updating…" while a fetch runs, otherwise
          "New coverage available" when a newer revision waits. The slot is
          always rendered at a fixed height, so the message never moves the
          stories. The Refresh button stays enabled throughout; a press
          applies waiting coverage even mid-fetch and keeps its focus. */}
      <p role="status" className="front-updating">{query.isFetching ? 'Updating…' : available ? <>
        <span>New coverage available</span>
        {newCount > 0 && <> <span className="front-available-count">· {newCount} new {newCount === 1 ? 'story' : 'stories'}</span></>}
      </> : ''}</p>
      {actionError && <p role="alert" className="banner inline problem">{actionError}</p>}
      {query.isError && page && <p role="alert" className="banner inline">Could not refresh the front page. Showing the last update from <time dateTime={updatedAt}>{longDate(updatedAt)}</time>. <button type="button" className="quiet small" onClick={() => {void query.refetch()}}>Try again</button></p>}
    </header>
    <div className="front-agents">
      <TodayAgents since={since} onOpen={entry => onOpen(entry)} />
    </div>
    {sections.length === 0
      ? noFeeds ? <EmptyPaper />
      : <div className="empty-state"><h2>No stories in this window</h2><p>Nothing was chosen from the past {period === 'weekly' ? '7 days' : '24 hours'}.</p></div>
      : <div className="front-sections">
        {sections.map((section, index) => {
          // Two names that sanitize alike must not share an id, so the index
          // prefixes the slug.
          const id = `front-section-${index}-${section.name.replace(/[^a-z0-9]+/gi, '-').toLowerCase()}`
          return <section className="front-section" key={section.name} aria-labelledby={id}>
          <h3 className="front-section-name" id={id}>{section.name}</h3>
          <div className="front-stories">
            {section.stories.map(story => <Story key={story.id} story={story} period={period} lead={story.id === leadID} actions={actions} expanded={expanded.has(story.id)} onToggleCoverage={toggleCoverage} onOpen={entry => onOpen(entry)} onSelect={onSelect} />)}
          </div>
        </section>})}
      </div>}
    <div className="front-session">
      <SessionChanges since={sessionStart} />
    </div>
    {sections.length > 0 && <Colophon period={period} setAt={dated} font={font} />}
  </section>
}
