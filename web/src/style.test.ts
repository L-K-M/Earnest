import {readFileSync} from 'node:fs'
import {expect, it} from 'vitest'

// Comments may name light-dark(); only declarations matter here.
const css = readFileSync(new URL('./style.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const frontCSS = readFileSync(new URL('./front-layout.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')

it('reserves front-page picture space before slow images arrive', () => {
  const picture = frontCSS.match(/\.front-image, \.front-story\.lead \.front-image\s*\{([^}]*)\}/)?.[1] ?? ''
  expect(picture).toMatch(/aspect-ratio:\s*4 \/ 3/)
  expect(picture).toContain('object-fit: contain')
  const lead = frontCSS.match(/\n\.front-story\.lead \.front-image\s*\{([^}]*)\}/)?.[1] ?? ''
  expect(lead).toMatch(/aspect-ratio:\s*16 \/ 10/)
  expect(css).toMatch(/\.front-updating\s*\{[^}]*min-height:/)
})

// Custom properties accept any value, so a light-dark() declaration in the same
// rule as a plain one would win and then fail at every var() in browsers
// without light-dark(). Plain values stay outside, light-dark() only behind
// @supports, and every themed token has a plain light value.
it('keeps light-dark tokens behind @supports with plain light values outside', () => {
  const guard = css.indexOf('@supports (color: light-dark(#000, #fff))')
  expect(guard).toBeGreaterThan(0)
  const guarded = css.slice(guard, css.indexOf('\n}\n', guard))
  const outside = css.slice(0, guard) + css.slice(guard + guarded.length)
  expect(outside).not.toContain('light-dark(')
  // The plain values live in the same selector's base rule, just before the
  // guard; other theme blocks declaring a token do not count.
  const selector = ':root, [data-theme=light], [data-theme=dark] {'
  const baseStart = css.lastIndexOf(selector, guard)
  expect(baseStart).toBeGreaterThanOrEqual(0)
  const base = css.slice(baseStart, css.indexOf('}', baseStart))
  // Every token the guard themes, including composite ones such as --shadow.
  const names = [...guarded.matchAll(/--([\w-]+):/g)].map(match => match[1])
  expect(names.length).toBeGreaterThan(0)
  for (const name of names) expect(base, `plain value for --${name}`).toMatch(new RegExp(`--${name}:\\s*[^;]*[^;\\s]`))
  // Where the whole value is light-dark(), the plain value is its light half.
  for (const [, name, light] of guarded.matchAll(/--([\w-]+):\s*light-dark\(([^,]+(?:\([^)]*\))?[^,]*),/g)) {
    expect(base, `plain value for --${name}`).toContain(`--${name}: ${light.trim()};`)
  }
})

it('lets the sync indicator shrink so its ellipsis engages', () => {
  expect(css).toMatch(/\.sync-indicator span\s*\{[^}]*min-width:\s*0/)
})

const toneNames = ['orange', 'amber', 'plum', 'purple', 'blue', 'green']

function ruleBody(selector: string, from = 0): string {
  const start = css.indexOf(selector, from)
  expect(start, `missing rule ${selector}`).toBeGreaterThanOrEqual(0)
  const open = css.indexOf('{', start)
  return css.slice(open + 1, css.indexOf('}', open))
}

function tokens(body: string): Map<string, string> {
  return new Map([...body.matchAll(/--([\w-]+)\s*:\s*([^;]+);/g)].map(match => [match[1], match[2].trim()]))
}

// Reading narrows a title (regular weight), so it can wrap to fewer lines.
// The hidden copy that reserves the unread lines must stay semibold and share
// the title's grid cell, or rows shrink again when an article is read. The
// dot hangs in the row's left padding, out of the text, or the title moves
// sideways when the dot goes.
it('keeps a title in place in every row state', () => {
  const title = ruleBody('\n.entry-title {')
  expect(title).toContain('display: grid')
  expect(title).toContain('position: relative')
  expect(ruleBody('.entry-title-text, .entry-title::after {')).toContain('grid-area: 1 / 1')
  const reserve = ruleBody('\n.entry-title::after {')
  expect(reserve).toContain('content: attr(data-title)')
  expect(reserve).toContain('visibility: hidden')
  expect(reserve).toContain('font-weight: var(--unread-weight)')
  expect(reserve).not.toContain('text-indent')
  expect(ruleBody('.entry[data-unread] .entry-title {')).toContain('font-weight: var(--unread-weight)')
  const dot = ruleBody('\n.unread-dot {')
  expect(dot).toContain('position: absolute')
  expect(dot).toContain('left: calc((var(--entry-gutter) + var(--unread-dot)) / -2)')
  expect(ruleBody('\n.entry {')).toMatch(/padding: \S+ \S+ \S+ var\(--entry-gutter\);/)
})

// The reader toolbar's shortcut hints show only whole: the strip is one
// control tall and clips, so a hint that does not fit wraps out of sight,
// and its empty first item keeps even the first hint from overflowing. Touch
// devices without a keyboard get none.
it('clips shortcut hints that do not fit whole and hides them on touch', () => {
  const strip = ruleBody('\n.tool-hints {')
  for (const declaration of ['flex-wrap: wrap', 'height: var(--control)', 'overflow: hidden', 'min-width: 0']) expect(strip).toContain(declaration)
  expect(ruleBody('\n.tool-hints::before {')).toContain('height: var(--control)')
  expect(ruleBody('\n.tool-hint {')).toContain('height: var(--control)')
  const coarse = css.slice(css.lastIndexOf('@media (pointer: coarse) {'))
  expect(coarse.slice(0, coarse.indexOf('\n}\n'))).toMatch(/\.tool-hint\b[^{]*\{\s*display: none/)
})

it('hides the reader toolbar scrollbar in Chromium and WebKit', () => {
  // scrollbar-width alone hides it in Firefox and recent Chromium; older
  // Chromium and Safari need the WebKit pseudo-element so the track never
  // covers the toolbar on a narrow pane.
  const toolbar = ruleBody('\n.reader-toolbar {')
  expect(toolbar).toContain('scrollbar-width: none')
  expect(css).toMatch(/\.reader-toolbar::-webkit-scrollbar\s*\{[^}]*display:\s*none/)
})

it('defines the icon tones and the sign-in glow in every theme block', () => {
  const guard = css.indexOf('@supports (color: light-dark(#000, #fff))')
  const base = tokens(ruleBody(':root, [data-theme=light], [data-theme=dark] {'))
  const guarded = tokens(ruleBody(':root, [data-theme=light], [data-theme=dark] {', guard))
  const black = tokens(ruleBody('[data-theme=black]'))
  const eink = tokens(ruleBody('[data-theme=eink]'))
  for (const name of [...toneNames, 'glow']) {
    expect(base.has(name), `base rule has --${name}`).toBe(true)
    expect(guarded.has(name), `@supports rule has --${name}`).toBe(true)
    expect(black.has(name), `black theme has --${name}`).toBe(true)
    expect(eink.has(name), `e-ink theme has --${name}`).toBe(true)
  }
  for (const name of toneNames) expect(eink.get(name)).toBe('#000')
  expect(black.get('glow')).toBe('transparent')
  expect(eink.get('glow')).toBe('transparent')
})

// WCAG 2 relative luminance, then the contrast ratio between two hex colors.
function luminance(hex: string): number {
  const value = hex.replace('#', '')
  const [r, g, b] = [0, 2, 4].map(offset => {
    const srgb = parseInt(value.slice(offset, offset + 2), 16) / 255
    return srgb <= 0.04045 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string): number {
  const la = luminance(a)
  const lb = luminance(b)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

function lightDark(value: string): [string, string] {
  const inner = value.replace(/^light-dark\(/, '').replace(/\)$/, '')
  const comma = inner.indexOf(',')
  return [inner.slice(0, comma).trim(), inner.slice(comma + 1).trim()]
}

it('keeps every icon tone legible on every surface', () => {
  const guard = css.indexOf('@supports (color: light-dark(#000, #fff))')
  const base = tokens(ruleBody(':root, [data-theme=light], [data-theme=dark] {'))
  const guarded = tokens(ruleBody(':root, [data-theme=light], [data-theme=dark] {', guard))
  const lightSurfaces = ['#f8f6ef', '#ffffff', '#f0ede3', '#f9e7d4', '#f4ede2']
  const darkSurfaces = ['#1c1c1a', '#242424', '#2c2c2a', '#000000', '#3a302a', '#2c2825']
  for (const name of toneNames) {
    const light = base.get(name)
    const dark = guarded.get(name)
    expect(light, `--${name} light half`).toBeTruthy()
    expect(dark, `--${name} dark half`).toBeTruthy()
    const [, darkValue] = lightDark(dark!)
    for (const surface of lightSurfaces) expect(contrast(light!, surface), `${name} on ${surface}`).toBeGreaterThanOrEqual(3)
    for (const surface of darkSurfaces) expect(contrast(darkValue, surface), `${name} on ${surface}`).toBeGreaterThanOrEqual(4.5)
  }
})

it('keeps remaining small controls at least 24px tall', () => {
  // These links, disclosures and wrapped checkbox labels were 16-23px tall,
  // under the 24px WCAG 2.2 target minimum; touch screens use the app's
  // 44px control height.
  const coverage = ruleBody('\n.front-coverage-list a {')
  expect(coverage).toContain('display: inline-flex')
  expect(coverage).toMatch(/min-block-size:\s*1\.5rem/)
  const title = ruleBody('\n.feed-title {')
  expect(title).toContain('display: inline-flex')
  expect(title).toMatch(/min-block-size:\s*1\.5rem/)
  const site = ruleBody('\n.feed-site a {')
  expect(site).toMatch(/min-block-size:\s*1\.5rem/)
  expect(site).toMatch(/min-inline-size:\s*1\.5rem/)
  expect(ruleBody('\n.feed-edit > summary {')).toMatch(/min-block-size:\s*1\.5rem/)
  expect(ruleBody('\n.empty-state p > a:only-child {')).toMatch(/min-block-size:\s*1\.5rem/)
  expect(ruleBody('\nlabel:has(> input[type=checkbox]), label:has(> input[type=radio]), label.check {')).toMatch(/min-block-size:\s*1\.5rem/)
  const coarseStart = css.lastIndexOf('@media (pointer: coarse) {')
  // Coarse overrides must come after the base rules or the later base rule
  // wins the cascade and touch targets stay at 24px.
  for (const selector of ['.front-coverage-list a {', '.feed-title {', '.feed-edit > summary {', '.feed-site a {', '.empty-state p > a:only-child {']) expect(css.indexOf(selector)).toBeLessThan(coarseStart)
  const coarse = css.slice(coarseStart)
  const block = coarse.slice(0, coarse.indexOf('\n}\n'))
  for (const selector of ['.front-coverage-list a', '.feed-title', '.feed-edit > summary', '.feed-site a', '.empty-state p > a:only-child']) expect(block).toContain(selector)
  expect(block).toMatch(/label:has\(> input\[type=checkbox\]\)[^}]*min-block-size:\s*var\(--control\)/)
  expect(block).toMatch(/\.feed-site a\s*\{[^}]*min-inline-size:\s*var\(--control\)/)
})

it('centres sign-in and keeps an idle primary action distinct', () => {
  const login = ruleBody('\n.login {')
  expect(login).toContain('min-height: 100dvh')
  expect(login).toContain('justify-content: center')
  expect(ruleBody('\nbutton.primary:disabled {')).toContain('background: var(--surface-2)')
})

it('gives the front windows a real segmented control', () => {
  const tabs = ruleBody('\n.front-tabs {')
  expect(tabs).toContain('display: inline-flex')
  expect(tabs).toContain('border: 1px solid var(--line)')
  expect(tabs).toContain('background: var(--surface-2)')
  expect(ruleBody('\n.front-tab.current {')).toContain('background: var(--surface)')
})

it('puts translucent materials behind a backdrop-filter support check', () => {
  const supports = css.indexOf('@supports ((-webkit-backdrop-filter: blur(1px)) or (backdrop-filter: blur(1px)))')
  expect(supports).toBeGreaterThan(0)
  const block = css.slice(supports, css.indexOf('\n}\n', supports))
  expect(block).toMatch(/\.sidebar\s*\{[^}]*backdrop-filter:\s*blur/)
  expect(block).toMatch(/dialog\.palette[^{]*\{[^}]*backdrop-filter:\s*blur/)
})

// The front page's "Read" label is small text, not an icon, so its tone needs
// the AA text ratio on the card surfaces it sits on.
it('keeps the read label legible on the front page card', () => {
  const base = tokens(ruleBody(':root, [data-theme=light], [data-theme=dark] {'))
  const green = base.get('green')
  expect(green).toBeTruthy()
  for (const surface of ['#ffffff', '#f8f6ef']) {
    expect(contrast(green!, surface)).toBeGreaterThanOrEqual(4.5)
  }
})

// The front story renders as a borderless newspaper column (front-layout.css
// wins the cascade), so the card-era hover shadow paints a ghost rectangle
// around transparent content. Hover feedback belongs to the headline link.
it('keeps card shadows off the borderless front story', () => {
  expect(frontCSS).toMatch(/\.front-story\s*\{[^}]*border:\s*0/)
  expect(css).not.toMatch(/\.front-story:hover/)
  expect(css).not.toMatch(/\.front-story\s*\{[^}]*box-shadow/)
})

// A lead that spans two grid rows is stretched to the height of the two
// stories stacked beside it; a text-only lead then leaves a measured hole
// of blank paper before the next row. Only a lead with a picture is tall
// enough to earn the second row, and a text lead hugs its content so its
// hairline rule marks where the story actually ends.
it('spans the lead across two rows only when it carries a picture', () => {
  const wide = frontCSS.slice(frontCSS.indexOf('@container newspaper (min-width: 62rem)'))
  expect(wide).toMatch(/\.front-story\.lead:has\(\.front-image\)\s*\{[^}]*grid-row:\s*span 2/)
  expect(wide).not.toMatch(/\.front-story\.lead\s*\{[^}]*grid-row/)
  expect(wide).toMatch(/\.front-story\.lead\s*\{[^}]*align-self:\s*start/)
})

// The front page lives in the list pane, which the river-oriented print
// rules hide, while front-layout.css hides the reader pane when no article
// is open: without front-page print rules the paper prints as a blank
// sheet. Printing the paper shows it in one column, keeps stories whole
// across page breaks, and prints in daylight whatever the screen theme.
it('prints the front page instead of a blank sheet', () => {
  const print = css.slice(css.indexOf('@media print'))
  expect(print).toMatch(/\.panes:has\(\.front\):not\(\.reading\)[^{]*\.list-pane\s*\{[^}]*display:\s*block/)
  expect(print).toMatch(/\.panes:has\(\.front\):not\(\.reading\)[^{]*\.front-story\s*\{[^}]*break-inside:\s*avoid/)
  expect(print).toMatch(/:root\s*\{[^}]*color-scheme:\s*light/)
})

// A printed sheet is white paper: the screen theme paints the body in its
// paper tone, which would leave a tinted block under the last story on the
// final page, and the skip link is fixed chrome that repeats on every page.
it('prints on plain white paper without the skip link', () => {
  const print = css.slice(css.indexOf('@media print'))
  expect(print).toMatch(/\.skip-link\s*\{[^}]*display:\s*none/)
  expect(print).toMatch(/html,\s*body\s*\{[^}]*background:\s*#fff/)
})

it('keeps a one-line front-page headline link at least 24px tall', () => {
  // A headline link is only as tall as its line-height (~20px) unless the
  // rule gives it a block size; 24px is the WCAG 2.2 target minimum.
  const rule = frontCSS.match(/\n\.front-headline a\s*\{([^}]*)\}/)?.[1] ?? ''
  expect(rule).toMatch(/display:\s*inline-block/)
  expect(rule).toMatch(/min-block-size:\s*1\.5rem/)
  const coarse = frontCSS.match(/@media \(pointer: coarse\)\s*\{[\s\S]*?\.front-headline a\s*\{([^}]*)\}/)?.[1] ?? ''
  expect(coarse).toMatch(/min-block-size:\s*var\(--control\)/)
})
