import {useEffect, useId, useRef, useState, type ReactNode, type RefObject} from 'react'
import {useQuery} from '@tanstack/react-query'
import {originalURL, type Entry, type ReaderActions, type Subscription} from './reader'
import {readerURL} from './reader'
import {request} from './request'
import {Typography, settingsInput, withoutFeedOverride, type ReadingSettings} from './Settings'
import {OfflineArticle, useOnline} from './offline/Offline'
import {MoreLikeThis} from './search/Search'
import {Summary} from './pipeline/Pipeline'
import {SendActions} from './integrations/Integrations'
import {Icon} from './Icon'
import {longDate} from './format'
import {Enclosures} from './Enclosures'

// A shortcut reminder for the toolbar's spare room: keys pressed alone and
// what they do, such as j and k for the next or previous article.
export type KeyHint = {keys: readonly string[]; label: string}

type TypographyTriple = Pick<ReadingSettings, 'theme' | 'measure' | 'font'>
const sameTriple = (a: TypographyTriple, b: TypographyTriple) => a.theme === b.theme && a.measure === b.measure && a.font === b.font
// A signed content URL is a capability the server issues for hours. Reuse it
// for a bounded time instead of discarding it on every unmount, which made
// every reopen of an article refetch the URL. The window stays far under the
// ticket's lifetime, so an expired URL is never served from the cache, and
// the account is part of the key so a URL is never reused across accounts.
const CONTENT_URL_REUSE_MS = 30 * 60_000

// A slim reading-progress edge at the top of the reader pane. It reads the
// scroller directly and writes a transform, so ordinary scrolling causes no
// React re-render. The bar is decorative: the article itself and the scroll
// position carry the same information to assistive technology.
function ReadingProgress({scroller, entryID}: {scroller: RefObject<HTMLDivElement | null>; entryID?: number}) {
  const bar = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    const node = scroller.current
    if (!node) return
    const update = () => {
      const range = node.scrollHeight - node.clientHeight
      const value = range > 0 ? Math.min(1, Math.max(0, node.scrollTop / range)) : 0
      if (bar.current) bar.current.style.transform = `scaleX(${value})`
    }
    update()
    node.addEventListener('scroll', update, {passive: true})
    if (typeof ResizeObserver === 'undefined') return () => node.removeEventListener('scroll', update)
    // The scroller's own box does not grow when its content does; observe
    // the content too, so images, fonts and async sections refresh the bar
    // without waiting for the user to scroll.
    let observer = new ResizeObserver(update)
    const observe = () => {
      observer.disconnect()
      observer = new ResizeObserver(update)
      for (const target of [node, ...node.children]) observer.observe(target)
    }
    observe()
    // Sections are added and replaced as summaries and bodies settle.
    const mutations = typeof MutationObserver === 'undefined' ? null : new MutationObserver(observe)
    mutations?.observe(node, {childList: true, subtree: true})
    return () => {
      node.removeEventListener('scroll', update)
      observer.disconnect()
      mutations?.disconnect()
    }
  }, [scroller, entryID])
  return <div className="reader-progress" aria-hidden="true"><span ref={bar} /></div>
}

export function Reader({entry, subscription, settings, actions, onClose, onSettings, renderBody, onOpen, onNotify, hints = [], userID = 0}: {entry: Entry; subscription?: Subscription; settings: ReadingSettings; actions: ReaderActions; onClose: () => void; onSettings: (value: ReadingSettings) => void; renderBody: (url: string) => ReactNode; onOpen?: (entry: Entry) => void; onNotify?: (message: string) => void; hints?: readonly KeyHint[]; userID?: number}) {
  const online = useOnline()
  const ids = useId()
  const title = useRef<HTMLHeadingElement>(null)
  const firstTypographyField = useRef<HTMLDivElement>(null)
  const [error, setError] = useState('')
  const feedOverrideKey = String(entry.feed_id)
  const hasOverride = feedOverrideKey in settings.feed_overrides
  const typography = {...settings, ...settings.feed_overrides[feedOverrideKey]}
  // The draft holds only the typography triple, so saving stores a clean
  // per-feed override instead of the whole settings document.
  const triple: TypographyTriple = {theme: typography.theme, measure: typography.measure, font: typography.font}
  const [overrideDraft, setOverrideDraft] = useState<TypographyTriple>(triple)
  const [draftBase, setDraftBase] = useState<TypographyTriple>(triple)
  // Settings can change under the open reader (another tab, a sync refresh).
  // A clean draft follows them; a draft carrying this reader's own edits
  // keeps them, so saving never silently reverts a newer choice.
  if (!sameTriple(triple, draftBase)) {
    setDraftBase(triple)
    if (sameTriple(overrideDraft, draftBase)) setOverrideDraft(triple)
  }
  const [savingOverride, setSavingOverride] = useState(false)
  const [dark, setDark] = useState(() => window.matchMedia('(prefers-color-scheme: dark)').matches)
  // Some feeds carry no publisher link. Copying or sharing then uses the
  // reader's own address, and the original is not offered at all.
  const original = originalURL(entry)
  const shareURL = original ?? window.location.href
  const scroller = useRef<HTMLDivElement>(null)
  useEffect(() => { title.current?.focus({preventScroll: true}) }, [entry.id])
  useEffect(() => {
    const query = window.matchMedia('(prefers-color-scheme: dark)')
    const changed = () => setDark(query.matches)
    query.addEventListener('change', changed)
    return () => query.removeEventListener('change', changed)
  }, [])
  const content = useQuery({queryKey: ['content', userID, entry.id, typography.theme, typography.measure, typography.font], enabled:online, staleTime:CONTENT_URL_REUSE_MS, gcTime:CONTENT_URL_REUSE_MS, queryFn: () => request<{url: string}>(`/web/content-url/${entry.id}`)})
  // A cached capability can't load a new frame offline. Preserve a frame
  // already mounted in this reader across a network interruption.
  const url = content.data && !content.isError ? readerURL(content.data.url, typography, dark) : null
  const [mountedURL, setMountedURL] = useState<string | null>(null)
  const frameURL = online || url === mountedURL ? url : null
  if (mountedURL !== frameURL) setMountedURL(frameURL)
  const state = actions.state(entry)
  // The reading surface takes the article frame's palette, so a per-feed
  // theme never leaves a light frame floating on a dark pane.
  const surface = typography.theme === 'system' ? (dark ? 'dark' : 'light') : typography.theme
  const canShare = typeof navigator.share === 'function'
  function act(register: 'seen' | 'shelf' | 'kept', value: 'unseen' | 'done' | 'later' | 'none' | boolean) {
    void actions.act(entry, register, value).catch(error => setError(error instanceof Error ? error.message : 'Could not save action.'))
  }
  async function copyLink() {
    try {
      await navigator.clipboard.writeText(shareURL)
      onNotify?.(original ? 'Link to the original copied.' : 'Link to this article copied.')
    } catch {
      setError('Could not copy the link. Your browser may need permission to use the clipboard.')
    }
  }
  async function share() {
    try {
      await navigator.share({title: entry.title || undefined, url: shareURL})
    } catch (cause) {
      // Closing the share sheet is a choice, not an error.
      if (!(cause instanceof DOMException && cause.name === 'AbortError')) setError('Could not open the share sheet.')
    }
  }
  async function override(value: {theme: ReadingSettings['theme']; measure: number; font: ReadingSettings['font']}) {
    setSavingOverride(true)
    try {
      const next = {...settings, feed_overrides: {...settings.feed_overrides, [feedOverrideKey]: value}}
      onSettings(await request<ReadingSettings>('/v1/settings', {method: 'PUT', body: JSON.stringify(settingsInput(next))}))
      setError('')
      onNotify?.('Typography saved for this feed.')
    } catch (error) { setError(error instanceof Error ? error.message : 'Could not save feed typography.') }
    finally { setSavingOverride(false) }
  }
  async function resetOverride() {
    setSavingOverride(true)
    try {
      const next = withoutFeedOverride(settings, feedOverrideKey)
      onSettings(await request<ReadingSettings>('/v1/settings', {method: 'PUT', body: JSON.stringify(settingsInput(next))}))
      setOverrideDraft({theme: next.theme, measure: next.measure, font: next.font})
      setError('')
      onNotify?.('This feed uses your account typography again.')
    } catch (error) { setError(error instanceof Error ? error.message : 'Could not reset feed typography.') }
    finally { setSavingOverride(false) }
  }
  const date = entry.published_at || entry.first_seen_at
  const shelf = state.shelf.value === 'done' ? 'Done' : state.shelf.value === 'later' ? 'Later' : ''
  return <article className="reader" aria-labelledby={`${ids}-title`} data-theme={surface} data-font={typography.font} style={{'--measure': typography.measure} as React.CSSProperties}>
    <ReadingProgress scroller={scroller} entryID={entry.id} />
    <div className="reader-toolbar" role="group" aria-label="Article actions">
      <button type="button" className="tool back" onClick={onClose} title="Back (Esc or c)" aria-keyshortcuts="Escape c"><Icon name="back" /><span className="label">Back</span></button>
      <span className="tool-divider" aria-hidden="true" />
      <button type="button" className="tool" data-tone="green" onClick={() => act('shelf', 'done')} title="Done (e)" aria-keyshortcuts="e"><Icon name="done" /><span className="label">Done</span></button>
      <button type="button" className="tool" data-tone="amber" aria-pressed={state.shelf.value === 'later'} onClick={() => act('shelf', state.shelf.value === 'later' ? 'none' : 'later')} title="Later (s)" aria-keyshortcuts="s"><Icon name="later" /><span className="label">Later</span></button>
      <button type="button" className="tool" data-tone="plum" aria-pressed={state.kept.value === true} onClick={() => act('kept', state.kept.value !== true)} title="Keep (f)" aria-keyshortcuts="f"><Icon name="keep" /><span className="label">Keep</span></button>
      <button type="button" className="tool" onClick={() => act('seen', 'unseen')} title="Mark unread (u)" aria-keyshortcuts="u m Shift+U"><Icon name="unread" /><span className="label">Mark unread</span></button>
      {/* The hints repeat the shortcut help for sighted keyboard users; the
          buttons carry their own keys, and ? lists every one. */}
      <span className="tool-spacer tool-hints" aria-hidden="true">{hints.map(hint => <span key={hint.label} className="tool-hint">{hint.keys.map(key => <kbd key={key}>{key}</kbd>)}<span>{hint.label}</span></span>)}</span>
      <SendActions key={entry.id} entryID={entry.id} onNotify={onNotify} />
      <button type="button" className={`tool secondary copy${canShare ? ' has-share' : ''}`} onClick={() => {void copyLink()}} title={original ? 'Copy link to the original' : 'Copy link to this article'}><Icon name="link" /><span className="label">Copy link</span></button>
      {canShare && <button type="button" className="tool secondary" onClick={() => {void share()}} title="Share"><Icon name="share" /><span className="label">Share</span></button>}
      {original && <a className="tool secondary" href={original} target="_blank" rel="noopener noreferrer" title="Open original (v)" aria-keyshortcuts="v"><Icon name="external" /><span className="label">Open original</span></a>}
      <button type="button" className="tool secondary" popoverTarget={`${ids}-typography`} title="Typography for this feed"><Icon name="type" /><span className="label">Typography</span></button>
    </div>
    <div className="reader-scroll" ref={scroller}>
      <header className="article-header">
        <h2 id={`${ids}-title`} ref={title} tabIndex={-1} dir="auto">{original ? <a href={original} target="_blank" rel="noopener noreferrer">{entry.title || 'Untitled'}</a> : (entry.title || 'Untitled')}</h2>
        <p className="article-meta"><span dir="auto">{subscription?.title || 'Feed'}</span>{entry.author && <> · <span dir="auto">{entry.author}</span></>}{date && <> · <time dateTime={date}>{longDate(date)}</time></>}{shelf && <> · <span className="chip" data-tone={state.shelf.value === 'done' ? 'green' : 'amber'}>{shelf}</span></>}{state.kept.value === true && <> · <span className="chip" data-tone="plum">Kept</span></>}</p>
      </header>
      <Enclosures entry={entry} />
      <Summary entryID={entry.id}/>
      {error && <p role="alert" className="banner problem inline">{error} <button type="button" className="quiet" onClick={() => setError('')}>Dismiss</button></p>}
      {/* While offline the query is disabled and keeps its error; its Try
          again could not work, and the offline notice already says the
          state, so the banner stays hidden until the connection returns. */}
      {online && content.error && <p role="alert" className="banner problem inline">{content.error.message} <button type="button" onClick={() => { void content.refetch() }}>Try again</button></p>}
      {online && content.isPending && <div className="article-loading" aria-busy="true"><p role="status" className="sr-only">Opening article…</p><div className="skeleton line" /><div className="skeleton line" /><div className="skeleton line short" /></div>}
      <div className="article-body">{frameURL ? renderBody(frameURL) : (!online || content.isError) && <OfflineArticle entryID={entry.id}/>}</div>
      {onOpen && online && <MoreLikeThis key={entry.id} entryID={entry.id} onOpen={onOpen}/>}
    </div>
    <div id={`${ids}-typography`} popover="auto" className="popover" aria-labelledby={`${ids}-typography-title`} onToggle={event => { if ((event.nativeEvent as ToggleEvent).newState === 'open') firstTypographyField.current?.querySelector<HTMLElement>('select, input')?.focus() }}>
      <h3 id={`${ids}-typography-title`}>Typography for {subscription?.title || 'this feed'}</h3>
      <form onSubmit={event => {event.preventDefault();void override(overrideDraft)}}>
        <div ref={firstTypographyField}><Typography value={overrideDraft} onChange={value => setOverrideDraft({...overrideDraft, ...value})} /></div>
        <p className="button-row"><button className="primary" disabled={savingOverride}>Save for this feed</button>{hasOverride && <button type="button" disabled={savingOverride} onClick={() => {void resetOverride()}}>Reset to account default</button>}</p>
      </form>
    </div>
  </article>
}
