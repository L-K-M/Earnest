import {useEffect, useRef, useState} from 'react'
import {Typography, type ReadingSettings} from './Settings'
import {
  defaultReadingSettings, healthPending, importOPML, isFirehose, latestSeq, listSubscriptions, newOp, normalizeFeedURLInput,
  patchSubscription, putSettings, readFileText, startRiverAt, subscribe, summarizeImport,
  type OPMLResult, type Subscription,
} from './feeds'

// Volume detection is bounded: the fetcher leases due feeds within a minute,
// so a short poll covers fast feeds without holding onboarding open-ended.
const HEALTH_POLLS = 8
const HEALTH_POLL_MS = 2500

function sleep(ms: number): Promise<void> { return new Promise(resolve => window.setTimeout(resolve, ms)) }
function message(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}

export function Onboarding({onComplete}: {onComplete: () => void}) {
  const alive = useRef(true)
  useEffect(() => () => { alive.current = false }, [])
  const [step, setStep] = useState<'import' | 'report' | 'mode'>('import')
  const [file, setFile] = useState<File | null>(null)
  const [results, setResults] = useState<OPMLResult[] | null>(null)
  const [subs, setSubs] = useState<Subscription[]>([])
  const [checking, setChecking] = useState(false)
  const [settings, setSettings] = useState<ReadingSettings>(defaultReadingSettings())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [dragging, setDragging] = useState(false)
  const [feedURL, setFeedURL] = useState('')
  const [feedError, setFeedError] = useState('')
  const [adding, setAdding] = useState(false)
  const [added, setAdded] = useState<string[]>([])
  // Each step replaces the buttons that led to it; take focus to its heading.
  const heading = useRef<HTMLHeadingElement>(null)
  const firstStep = useRef(true)
  useEffect(() => {
    if (firstStep.current) { firstStep.current = false; return }
    heading.current?.focus()
  }, [step])

  async function measure() {
    setChecking(true)
    try {
      for (let poll = 0; poll < HEALTH_POLLS; poll++) {
        const fresh = await listSubscriptions()
        if (!alive.current) return
        setSubs(fresh ?? [])
        if (!(fresh ?? []).some(healthPending)) break
        await sleep(HEALTH_POLL_MS)
      }
    } catch (cause) {
      if (alive.current) setError(message(cause, 'Could not check posting volume. You can review cadence in Feeds.'))
    } finally {
      if (alive.current) setChecking(false)
    }
  }

  async function upload(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!file) return
    setBusy(true)
    setError('')
    try {
      setResults(await importOPML(await readFileText(file)) ?? [])
      setStep('report')
      void measure()
    } catch (cause) {
      setError(message(cause, 'Could not import that OPML file.'))
    } finally {
      setBusy(false)
    }
  }

  function chooseFile(next: File | null) {
    setFile(next)
    setError('')
  }

  async function addFeed(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const normalized = normalizeFeedURLInput(feedURL)
    if (!normalized) {
      setFeedError('That does not look like a site address. Give the full URL, starting with https://.')
      return
    }
    setAdding(true)
    setFeedError('')
    try {
      const sub = await subscribe({url: normalized, cadence: 'today', op_id: newOp()})
      if (!alive.current) return
      setAdded(previous => [...previous, sub?.title || normalized])
      setFeedURL('')
    } catch (cause) {
      if (alive.current) setFeedError(message(cause, 'Could not add that feed.'))
    } finally {
      if (alive.current) setAdding(false)
    }
  }

  async function moveFirehoses() {
    setBusy(true)
    setError('')
    try {
      for (const sub of subs.filter(isFirehose)) await patchSubscription(sub.id, {cadence: 'week', op_id: newOp()})
      setStep('mode')
    } catch (cause) {
      setError(message(cause, 'Some feeds could not be moved to This week. You can move the rest in Feeds.'))
    } finally {
      setBusy(false)
    }
  }

  async function start(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      if (settings.reading_mode === 'river') {
        const seq = await latestSeq()
        if (seq > 0) await startRiverAt(seq)
      }
      await putSettings(settings)
      onComplete()
    } catch (cause) {
      setError(message(cause, 'Could not save your settings.'))
    } finally {
      setBusy(false)
    }
  }

  if (step === 'import') {
    return <section className="card" aria-labelledby="onboarding-title"><p className="step muted">Step 1 of 3</p><h2 id="onboarding-title" ref={heading} tabIndex={-1}>Welcome to Earnest</h2>
      <p>Bring your subscriptions from another reader, or add a feed to get started.</p>
      <form onSubmit={upload}>
        <label className={`opml-drop${dragging ? ' dragging' : ''}`}
          onDragOver={event => { event.preventDefault(); setDragging(true) }}
          onDragLeave={() => setDragging(false)}
          onDrop={event => {
            event.preventDefault()
            setDragging(false)
            const dropped = event.dataTransfer?.files?.[0]
            if (dropped) chooseFile(dropped)
          }}>
          <span className="opml-drop-title">{file ? file.name : 'OPML subscription file'}</span>
          <span id="opml-drop-hint" className="hint">{file ? 'Drop another file or choose one to replace it.' : 'Drop your file here, or choose one from your computer.'}</span>
          <input className="sr-only" aria-label="OPML subscription file" aria-describedby="opml-drop-hint" type="file" accept=".opml,.xml,text/x-opml,application/xml,text/xml" onChange={e => chooseFile(e.target.files?.[0] ?? null)} />
        </label>
        <details className="onboarding-help">
          <summary>Where do I find my OPML file?</summary>
          <p>Export your subscriptions from your current reader, then drop the file above.</p>
          <ul className="onboarding-readers">
            <li><strong>Feedly</strong>: open <a href="https://feedly.com/i/opml" target="_blank" rel="noreferrer noopener">feedly.com/i/opml</a> in a browser</li>
            <li><strong>Inoreader</strong>: Preferences, then the import and export section</li>
            <li><strong>FreshRSS</strong>: Subscription management, then Import / export</li>
            <li><strong>Miniflux</strong>: Feeds, then Export</li>
          </ul>
        </details>
        <div className="button-row">
          <button className={added.length === 0 ? 'primary' : undefined} disabled={busy || !file}>{busy ? 'Importing…' : 'Import and continue'}</button>
          {added.length === 0 && <button type="button" className="quiet" disabled={busy} onClick={() => setStep('mode')}>Skip: I will add feeds later</button>}
        </div>
        {error && <p role="alert">{error}</p>}
      </form>
      <form className="onboarding-add" onSubmit={addFeed} noValidate>
        <label>Or paste a site address<input type="url" value={feedURL} inputMode="url" autoComplete="url" spellCheck={false} placeholder="https://example.com"
          aria-invalid={feedError ? true : undefined} aria-describedby={feedError ? 'onboarding-feed-error' : undefined}
          onChange={event => {
            const next = event.target.value
            setFeedURL(next)
            if (feedError && (next.trim() === '' || normalizeFeedURLInput(next) !== null)) setFeedError('')
          }}
          onBlur={() => { if (feedURL.trim() !== '' && normalizeFeedURLInput(feedURL) === null) setFeedError('That does not look like a site address. Give the full URL, starting with https://.') }} /></label>
        <div className="button-row">
          <button disabled={adding || !feedURL.trim()}>{adding ? 'Adding…' : 'Add feed'}</button>
          {added.length > 0 && <button type="button" className="primary" disabled={busy || adding} onClick={() => setStep('mode')}>Continue</button>}
        </div>
        {feedError && <p id="onboarding-feed-error" role="alert">{feedError}</p>}
        {added.length > 0 && <p role="status">Subscribed to {added.join(', ')}.</p>}
      </form>
    </section>
  }

  if (step === 'report' && results) {
    const summary = summarizeImport(results)
    const firehoses = subs.filter(isFirehose)
    const pending = subs.filter(healthPending).length
    return <section className="card" aria-labelledby="report-title"><p className="step muted">Step 2 of 3</p><h2 id="report-title" ref={heading} tabIndex={-1}>Import complete</h2>
      <p>Found {summary.feeds} {summary.feeds === 1 ? 'feed' : 'feeds'}{summary.folders > 0 && ` in ${summary.folders} ${summary.folders === 1 ? 'folder' : 'folders'}`}. Nothing is marked read.</p>
      {summary.failed.length > 0 && <p role="alert">{summary.failed.length} could not be imported: {summary.failed.join('; ')}</p>}
      {checking && <p role="status">Measuring how busy your feeds are…</p>}
      {!checking && pending > 0 && <p>Volume is still being measured for {pending} {pending === 1 ? 'feed' : 'feeds'}; Feeds shows it once the first fetches finish.</p>}
      {!checking && firehoses.length > 0 && <>
        <p>{firehoses.length} {firehoses.length === 1 ? 'feed posts' : 'feeds post'} more than 20 a day. Put {firehoses.length === 1 ? 'it' : 'them'} in This week?</p>
        <button disabled={busy} onClick={() => { void moveFirehoses() }}>Move to This week</button>
      </>}
      {/* Continue is never blocked on the optional volume measurement; the
          firehose advice stays available in Manage feeds. */}
      <button disabled={busy} onClick={() => setStep('mode')}>{firehoses.length > 0 && !checking ? 'Keep in the river' : 'Continue'}</button>
      {error && <p role="alert">{error}</p>}
    </section>
  }

  return <section className="card" aria-labelledby="mode-title"><p className="step muted">Step 3 of 3</p><h2 id="mode-title" ref={heading} tabIndex={-1}>How do you like to read?</h2>
    <p>Front page brings together today's and this week's stories across your feeds. All articles lets you browse chronologically. These preferences apply to river lists.</p>
    <form onSubmit={start}>
      <fieldset><legend>Reading mode</legend>
        <label><input type="radio" name="reading_mode" checked={settings.reading_mode === 'river'} onChange={() => setSettings({...settings, reading_mode: 'river'})} /> A river that ends: resume where you left off; what you skip stays searchable.</label>
        <label><input type="radio" name="reading_mode" checked={settings.reading_mode === 'unread_counts'} onChange={() => setSettings({...settings, reading_mode: 'unread_counts'})} /> Unread counts: every feed keeps a count until you clear it.</label>
      </fieldset>
      {settings.reading_mode === 'river' && <label>Days Today feeds stay in the river<input type="number" min={1} max={365} value={settings.today_decay_days} onChange={e => {
        const today_decay_days = e.target.valueAsNumber
        setSettings({...settings, today_decay_days: Number.isFinite(today_decay_days) ? today_decay_days : defaultReadingSettings().today_decay_days})
      }} required /></label>}
      <Typography value={settings} onChange={value => setSettings({...settings, ...value})} />
      <label><input type="checkbox" checked={settings.single_key_shortcuts} onChange={e => setSettings({...settings, single_key_shortcuts: e.target.checked})} /> Single-key shortcuts</label>
      <button className="primary" disabled={busy}>{busy ? 'Starting…' : 'Start reading'}</button>
      {error && <p role="alert">{error}</p>}
    </form>
  </section>
}
