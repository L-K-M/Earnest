// Calm empty-state lines, rotated by day so the river does not repeat itself
// verbatim on every visit. The voice is sincere and a little dry, in the
// manner of a good reference librarian: a dry line in an empty state is a
// reference, not a theme (docs/research/ux.md, Personality).
export const EMPTY_STATES = [
  'Nothing new. A rare and beautiful thing.',
  'Nothing new since your last visit.',
  'The river is quiet.',
] as const

const DAY_MS = 86_400_000

export function emptyCopy(now: Date = new Date()): string {
  const day = Math.floor(now.getTime() / DAY_MS)
  const index = ((day % EMPTY_STATES.length) + EMPTY_STATES.length) % EMPTY_STATES.length
  return EMPTY_STATES[index]
}
