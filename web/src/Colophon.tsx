import type {FrontPeriod} from './front'
import type {ReadingSettings} from './Settings'
import {colophonLines, setColophonShown, useColophonShown} from './colophon'

// The paper's last word: a quiet colophon at the end of the front page that
// says how the edition was made, in the voice of a small newspaper. It shows
// itself only when there is an edition to speak of, and carries its own
// switch so it never shows itself unasked twice.
export function Colophon({period, setAt, font}: {period: FrontPeriod; setAt: string; font: ReadingSettings['font']}) {
  const shown = useColophonShown()
  if (!shown || !setAt) return null
  const lines = colophonLines(period, setAt, font)
  return <section className="front-colophon" aria-label="Colophon">
    <h3>Colophon</h3>
    {lines.map(line => <p key={line}>{line}</p>)}
    <p><button type="button" className="quiet small" onClick={() => setColophonShown(false)}>Hide this colophon</button></p>
  </section>
}
