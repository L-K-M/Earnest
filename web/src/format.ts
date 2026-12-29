// Human dates for lists and article headers. Lists use a compact age so a
// row stays one line; the full local date and time is always available in
// the <time> element's title and datetime attributes.
const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

export function shortAge(iso: string | undefined, now: Date = new Date()): string {
  if (!iso) return ''
  const at = new Date(iso)
  const time = at.getTime()
  if (Number.isNaN(time)) return ''
  const age = now.getTime() - time
  if (age < MINUTE) return 'now'
  if (age < HOUR) return `${Math.floor(age / MINUTE)} min`
  if (age < DAY) return `${Math.floor(age / HOUR)} h`
  if (age < 7 * DAY) return at.toLocaleDateString(undefined, {weekday: 'short'})
  return at.toLocaleDateString(undefined, at.getFullYear() === now.getFullYear() ? {month: 'short', day: 'numeric'} : {year: 'numeric', month: 'short', day: 'numeric'})
}

export function longDate(iso: string | undefined): string {
  if (!iso) return ''
  const at = new Date(iso)
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleString(undefined, {dateStyle: 'medium', timeStyle: 'short'})
}

// A newspaper dateline names the day, not the clock: "Tuesday, December 29,
// 2026". The full date and time stays available in the time element's title.
export function longDay(iso: string | undefined): string {
  if (!iso) return ''
  const at = new Date(iso)
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleDateString(undefined, {weekday: 'long', month: 'long', day: 'numeric', year: 'numeric'})
}

// The refresh line sits directly under the dateline, so it carries only the
// clock time: "Updated 9:01 PM".
export function shortTime(iso: string | undefined): string {
  if (!iso) return ''
  const at = new Date(iso)
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleTimeString(undefined, {timeStyle: 'short'})
}

// A stored page keeps its own update time, so the refresh line must say when
// that was relative to now: the clock time on the same day, the weekday within
// the week ("Updated Friday, 9:31 PM" for a paper loaded yesterday or opened
// offline on Monday), and the date after a week. Computed at render, so a page
// left open across midnight names the day once the day has passed.
export function updatedLabel(iso: string | undefined, now: Date = new Date()): string {
  if (!iso) return ''
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return ''
  const time = shortTime(iso)
  const dayStart = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  const days = Math.round((dayStart(now) - dayStart(at)) / DAY)
  if (days <= 0) return time
  if (days < 7) return `${at.toLocaleDateString(undefined, {weekday: 'long'})}, ${time}`
  const options: Intl.DateTimeFormatOptions = {month: 'short', day: 'numeric'}
  if (at.getFullYear() !== now.getFullYear()) options.year = 'numeric'
  return `${at.toLocaleDateString(undefined, options)}, ${time}`
}
