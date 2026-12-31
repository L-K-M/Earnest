import {useState} from 'react'
import {request} from './request'
import {useBlocker} from './router'
import {setColophonShown, useColophonShown} from './colophon'
import type {components} from './api.generated'

export type ReadingSettings = Omit<components['schemas']['ReaderSettings'], 'reading_mode' | 'theme' | 'font' | 'feed_overrides' | 'rev'> & {
  reading_mode: 'river' | 'unread_counts'
  theme: 'system' | 'light' | 'dark' | 'black' | 'eink'
  font: 'serif' | 'sans' | 'dyslexic'
  feed_overrides: Record<string, {theme?: ReadingSettings['theme']; measure?: number; font?: ReadingSettings['font']}>
  rev?: number
}
export const defaultSettings: ReadingSettings = {reading_mode: 'river', show_only_unread: false, today_decay_days: 2, single_key_shortcuts: true, theme: 'system', measure: 66, font: 'serif', feed_overrides: {}}
export function settingsInput(settings: ReadingSettings, opID: string = crypto.randomUUID()) {
  return {reading_mode:settings.reading_mode,show_only_unread:settings.show_only_unread,today_decay_days:settings.today_decay_days,single_key_shortcuts:settings.single_key_shortcuts,theme:settings.theme,measure:settings.measure,font:settings.font,feed_overrides:settings.feed_overrides,op_id:opID}
}

// The bounded numeric fields keep their text while editing so a value can be
// cleared and replaced. The draft only ever receives a finite number, and
// blur restores the last committed text when the field is left empty.
export function clampNumber(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

export function NumberField({value, onChange, min, max, required}: {value: number; onChange: (value: number) => void; min: number; max: number; required?: boolean}) {
  const [text, setText] = useState(() => String(value))
  const [editing, setEditing] = useState(false)
  // Adopt a value saved elsewhere unless this field is mid-edit.
  if (!editing && text !== String(value)) setText(String(value))
  function change(next: string) {
    // Typing is editing even if focus was not observed (tests, autofill).
    setEditing(true)
    setText(next)
    const parsed = Number(next)
    if (next !== '' && Number.isFinite(parsed)) onChange(parsed)
  }
  function commit() {
    const parsed = Number(text)
    if (text === '' || !Number.isFinite(parsed)) { setText(String(value)); return }
    const clamped = clampNumber(parsed, min, max)
    onChange(clamped)
    setText(String(clamped))
  }
  return <input type="number" value={text} min={min} max={max} required={required}
    onBlur={() => { setEditing(false); commit() }}
    onChange={event => change(event.target.value)} />
}

// withoutFeedOverride returns settings with one feed's typography override
// removed, so the feed inherits the account-wide typography again. It returns
// the input unchanged when the feed has no override.
export function withoutFeedOverride(settings: ReadingSettings, feedID: string): ReadingSettings {
  if (!(feedID in settings.feed_overrides)) return settings
  const feed_overrides = {...settings.feed_overrides}
  delete feed_overrides[feedID]
  return {...settings, feed_overrides}
}

export function Settings({settings, onSaved}: {settings: ReadingSettings; onSaved: (settings: ReadingSettings) => void}) {
  const [draft, setDraft] = useState(settings)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const comparable = (value: ReadingSettings) => JSON.stringify(settingsInput(value, ''))
  // Adopt settings saved elsewhere (another tab, a feed override) unless the
  // reader has unsaved edits of their own.
  const [base, setBase] = useState(settings)
  if (settings !== base) {
    setBase(settings)
    if (comparable(draft) === comparable(base)) setDraft(settings)
  }
  const dirty = comparable(draft) !== comparable(settings)
  const release = useBlocker(dirty, 'Leave without saving your reading settings?')
  async function save(event: React.FormEvent) {
    event.preventDefault()
    setSaving(true)
    // A field can hold an out-of-range number mid-edit; the server validates
    // the saved document, so clamp before sending rather than rejecting the
    // whole form for one boundary value.
    const nextDraft = {...draft, today_decay_days: clampNumber(draft.today_decay_days, 1, 365), measure: clampNumber(draft.measure, 62, 72)}
    try { const next = await request<ReadingSettings>('/v1/settings', {method: 'PUT', body: JSON.stringify(settingsInput(nextDraft))}); release(); onSaved(next); setDraft(next); setError(''); setSaved(true) }
    catch (error) { setError(error instanceof Error ? error.message : 'Could not save settings.') }
    finally { setSaving(false) }
  }
  return <form onSubmit={save} onChange={() => setSaved(false)}><h2>Reading settings</h2>
    <label>River lists<select value={draft.reading_mode} onChange={e => setDraft({...draft, reading_mode: e.target.value as ReadingSettings['reading_mode']})}><option value="river">Resume where you left off</option><option value="unread_counts">Keep unread counts</option></select></label>
    <label><input type="checkbox" checked={draft.show_only_unread ?? false} onChange={e => setDraft({...draft, show_only_unread: e.target.checked})} aria-describedby="unread-mode-help" /> Show only unread by default</label>
    <p id="unread-mode-help" className="muted">Show all and Show only unread above the article list let you switch for the current tab; reloading or signing out restores this default. Read articles stay in the current list until you reopen or refresh it. Front page, Later, Kept, Done and search include read articles.</p>
    <label>Days Today feeds stay in the river<NumberField value={draft.today_decay_days} onChange={today_decay_days => setDraft({...draft, today_decay_days})} min={1} max={365} required /></label>
    <p className="muted">These settings change river lists such as All articles. Front page always covers the past 24 hours or 7 days across your unmuted feeds.</p>
    <label><input type="checkbox" checked={draft.single_key_shortcuts} onChange={e => setDraft({...draft, single_key_shortcuts: e.target.checked})} /> Single-key shortcuts</label>
    <Typography value={draft} onChange={value => setDraft({...draft, ...value})} />
    <p className="button-row"><button className="primary" disabled={saving || !dirty}>{saving ? 'Saving…' : 'Save settings'}</button>{dirty && <button type="button" onClick={() => setDraft(settings)}>Discard changes</button>}{dirty ? <span className="muted">Unsaved changes</span> : saved && <span role="status" className="muted">Saved.</span>}</p>{error && <p role="alert">{error}</p>}
  </form>
}

// Device-local choices live outside the saved form: they belong to this
// browser, not to the account, and never take part in its dirty checking.
export function ColophonSetting() {
  const shown = useColophonShown()
  return <section aria-labelledby="colophon-setting-title">
    <h3 id="colophon-setting-title">Front page colophon</h3>
    <label><input type="checkbox" checked={shown} onChange={event => setColophonShown(event.target.checked)} /> Show the colophon at the end of the front page</label>
    <p className="muted">The colophon says how the edition was made: the hour it was set, the typeface and your own server. This choice is saved in this browser only.</p>
  </section>
}
type TypographySettings = Pick<ReadingSettings, 'theme' | 'measure' | 'font'>
const THEMES = [['system', 'Match the system'], ['light', 'Light'], ['dark', 'Dark'], ['black', 'True black'], ['eink', 'E-ink']] as const
export function Typography({value, onChange}: {value: TypographySettings; onChange: (value: TypographySettings) => void}) {
  return <fieldset><legend>Typography</legend>
    <label>Theme<select value={value.theme} onChange={e => onChange({...value, theme: e.target.value as ReadingSettings['theme']})}>{THEMES.map(([theme, label]) => <option key={theme} value={theme}>{label}</option>)}</select></label>
    <label>Measure (characters)<NumberField value={value.measure} onChange={measure => onChange({...value, measure})} min={62} max={72} required /></label>
    <label>Font<select value={value.font} onChange={e => onChange({...value, font: e.target.value as ReadingSettings['font']})}><option value="serif">Serif</option><option value="sans">Sans serif</option><option value="dyslexic">Dyslexia friendly</option></select></label>
  </fieldset>
}
