export const CSV_DELIMITERS = [',', ';', '\t', '|'] as const

/** Guesses the delimiter from the first line; the user can still change it. */
export function guessDelimiter(text: string): string {
  const line = text.split('\n', 1)[0] ?? ''
  let best = ','
  let most = 0
  for (const d of CSV_DELIMITERS) {
    const count = line.split(d).length - 1
    if (count > most) {
      best = d
      most = count
    }
  }
  return best
}
