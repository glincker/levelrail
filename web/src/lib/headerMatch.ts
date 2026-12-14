// Mirrors internal/trafficpolicy/match.go header rules. The per-rule count cap is a server
// setting that is not exposed, so the server error covers it.

export interface HeaderMatchInput {
  name: string
  value: string
  regex?: boolean
}

export type HeaderProblem =
  | 'name'
  | 'duplicate'
  | 'valueRequired'
  | 'valueChars'
  | 'valueTooLong'
  | 'wildcard'
  | 'regex'

const NAME = /^[A-Za-z0-9-]{1,64}$/
// eslint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u001f\u007f]/
// RE2 has no lookaround or backreferences, which JS would accept.
const NOT_RE2 = /\(\?(?:=|!|<=|<!|<[A-Za-z])|\\[1-9]/

export function headerProblems(
  headers: HeaderMatchInput[],
  maxValueLen: number,
): (HeaderProblem | null)[] {
  const seen = new Set<string>()
  return headers.map((h) => {
    if (!NAME.test(h.name)) return 'name'
    const key = h.name.toLowerCase()
    if (seen.has(key)) return 'duplicate'
    seen.add(key)
    if (!h.value) return 'valueRequired'
    if (CONTROL.test(h.value) || /[{}]/.test(h.value)) return 'valueChars'
    if (
      maxValueLen > 0 &&
      new TextEncoder().encode(h.value).length > maxValueLen
    ) {
      return 'valueTooLong'
    }
    if (h.regex) {
      if (NOT_RE2.test(h.value)) return 'regex'
      try {
        new RegExp(h.value)
      } catch {
        return 'regex'
      }
      return null
    }
    return h.value.includes('*') ? 'wildcard' : null
  })
}

// ref: 358e9ebc383b
