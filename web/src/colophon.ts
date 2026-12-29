import {useSyncExternalStore} from 'react'
import type {FrontPeriod, FrontStory} from './front'

// The colophon is a device-local display choice, like the last-visit
// timestamp: one key per browser, no account data leaves the device. Absence
// of the key means shown, so a reader who never thinks about it gets the
// paper's last word.
const KEY = 'earnest.colophon'
const CHANGED = 'earnest-colophon-changed'

function subscribe(refresh: () => void) {
  window.addEventListener('storage', refresh)
  window.addEventListener(CHANGED, refresh)
  return () => {
    window.removeEventListener('storage', refresh)
    window.removeEventListener(CHANGED, refresh)
  }
}

function readShown(): boolean {
  try { return localStorage.getItem(KEY) !== 'hidden' } catch { return true }
}

export function useColophonShown(): boolean {
  return useSyncExternalStore(subscribe, readShown, () => true)
}

export function setColophonShown(shown: boolean): void {
  try {
    if (shown) localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, 'hidden')
  } catch { /* Storage can be disabled; the choice then lasts for this visit. */ }
  window.dispatchEvent(new Event(CHANGED))
}

const WINDOW_LABEL: Record<FrontPeriod, string> = {daily: 'the past 24 hours', weekly: 'the past 7 days'}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`
}

// The lines a colophon says about the edition on screen, computed only from
// what the page already shows: stories, their coverage and source titles.
// Reading time is deliberately absent: the API carries no text length, and an
// estimate from truncated excerpts would not be honest. "Top authors" is
// absent for the same reason: author strings are publisher free text, often
// missing or an email address, so a ranking would mislead.
export function colophonLines(stories: FrontStory[], period: FrontPeriod): string[] {
  if (stories.length === 0) return []
  const feeds = new Set<number>()
  const storiesBySource = new Map<string, number>()
  let shared = 0
  for (const story of stories) {
    const storyFeeds = new Set<number>()
    const storySources = new Set<string>()
    for (const item of story.coverage ?? []) {
      if (item.entry.deleted) continue
      feeds.add(item.entry.feed_id)
      storyFeeds.add(item.entry.feed_id)
      storySources.add(item.source_title)
    }
    for (const source of storySources) storiesBySource.set(source, (storiesBySource.get(source) ?? 0) + 1)
    if (storyFeeds.size > 1) shared += 1
  }
  const lines = [`${plural(stories.length, 'story', 'stories')} from ${plural(feeds.size, 'feed', 'feeds')} over ${WINDOW_LABEL[period]}.`]
  if (shared > 0) lines.push(`${plural(shared, 'story appears', 'stories appear')} in more than one feed.`)
  // Most coverage names a source only when the edition actually has a most:
  // a unique leader with at least two stories, or exactly two tied leaders.
  const ranked = [...storiesBySource.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  const top = ranked[0]
  if (top && top[1] >= 2) {
    const tied = ranked.filter(([, count]) => count === top[1])
    if (tied.length === 1) lines.push(`Most coverage: ${top[0]} (${plural(top[1], 'story', 'stories')}).`)
    else if (tied.length === 2) lines.push(`Most coverage: ${tied[0][0]} and ${tied[1][0]} (${top[1]} stories each).`)
  }
  return lines
}
