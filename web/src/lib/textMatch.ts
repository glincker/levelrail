const SEPARATORS = /[\s\-_/.,:]+/
const TYPO_MIN_LENGTH = 4

/** True when a and b differ by at most one insert, delete, substitution or adjacent swap. */
export function withinOneEdit(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1) return false
  let i = 0
  while (i < a.length && i < b.length && a[i] === b[i]) i++
  if (i === a.length && i === b.length) return true
  const restA = a.slice(i)
  const restB = b.slice(i)
  if (a.length === b.length) {
    if (restA.slice(1) === restB.slice(1)) return true
    return (
      restA[0] === restB[1] &&
      restA[1] === restB[0] &&
      restA.slice(2) === restB.slice(2)
    )
  }
  return a.length > b.length
    ? restA.slice(1) === restB
    : restA === restB.slice(1)
}

function matchesWord(token: string, fields: readonly string[]): boolean {
  // Numbers are ids, ports and versions: a near miss there is a different thing.
  const typos = token.length >= TYPO_MIN_LENGTH && !/\d/.test(token)
  return fields.some((field) => {
    const words = field.split(SEPARATORS).filter(Boolean)
    if (words.join('').includes(token)) return true
    return (
      typos &&
      words.some(
        (w) =>
          withinOneEdit(token, w) ||
          withinOneEdit(token, w.slice(0, token.length)),
      )
    )
  })
}

/** List filter: every word of the query, in any order, anywhere in the fields. */
export function matchesText(query: string, ...fields: string[]): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  const hay = fields.map((f) => f.toLowerCase())
  if (hay.some((f) => f.includes(q))) return true
  // Without a letter it is an IP, port or offset, which only matches as typed.
  if (!/\p{L}/u.test(q)) return false
  const tokens = q.split(SEPARATORS).filter(Boolean)
  return tokens.length > 0 && tokens.every((t) => matchesWord(t, hay))
}

// ref: e6cca8e9d3a8
