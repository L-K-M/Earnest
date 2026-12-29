import type {FrontPeriod, FrontStory} from './front'
import {colophonLines, setColophonShown, useColophonShown} from './colophon'

// The paper's last word: a quiet colophon at the end of the front page, in
// the voice of a small newspaper. It counts only what the edition on screen
// contains, shows itself only when there is something to say, and carries its
// own switch so it never shows itself unasked twice.
export function Colophon({stories, period}: {stories: FrontStory[]; period: FrontPeriod}) {
  const shown = useColophonShown()
  const lines = colophonLines(stories, period)
  if (!shown || lines.length === 0) return null
  return <section className="front-colophon" aria-label="Colophon">
    <h3>Colophon</h3>
    {lines.map(line => <p key={line}>{line}</p>)}
    <p><button type="button" className="quiet small" onClick={() => setColophonShown(false)}>Hide this colophon</button></p>
  </section>
}
