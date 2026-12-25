import { ITEM_KEYWORDS, SYNONYM_GROUPS } from './paletteSearchIndex'
import { withinOneEdit } from './textMatch'

export { withinOneEdit }

const WORD_BREAK = /[\s\-_/.,:]+/

// Tier bases leave room for in-tier tie breaks (shorter text wins).
const PREFIX = 1000
const WORD_PREFIX = 700
const SUBSTRING = 450
const SUBSEQUENCE = 200
const TYPO = 120
// scoreToken adds at most this much tie-break to a tier base.
const SUBSEQUENCE_TIE = 41
// Typo tolerance only applies to queries at least this long, shorter ones would match everything.
const TYPO_MIN_LENGTH = 4
const KEYWORD_EXACT = 420
const KEYWORD_PREFIX = 380
const KEYWORD_SUBSTRING = 260

// Filler that carries no intent, so "my" never reaches "MySQL".
const STOPWORDS = new Set(
  'a am an and are be can could did do does for how i in is it its me my of on or our should that the this to was what when where why with your'.split(
    ' ',
  ),
)
// Verbs name an operation, so "start" must never match inside "restart".
const VERBS = new Set(
  'start stop restart deploy redeploy rollback cordon uncordon pause resume enable disable connect disconnect'.split(
    ' ',
  ),
)
/** Shorter words only match a whole word once they sit inside a longer query. */
export const MIN_PREFIX = 3

/** The words of a query that carry meaning; all of them when every one is filler. */
export function meaningful(tokens: readonly string[]): string[] {
  const kept = tokens.filter((t) => !STOPWORDS.has(t.toLowerCase()))
  return kept.length > 0 ? kept : [...tokens]
}

export const isVerb = (token: string) => VERBS.has(token.toLowerCase())

/** True when a verb in the query occurs in the text only inside another word. */
export function verbOnlyInside(query: string, text: string): boolean {
  const ws = words(text)
  return words(query).some(
    (t) =>
      isVerb(t) &&
      !ws.some((w) => w.startsWith(t)) &&
      ws.some((w) => w.includes(t)),
  )
}

function words(text: string): string[] {
  return text.toLowerCase().split(WORD_BREAK).filter(Boolean)
}

function isSubsequence(q: string, t: string): boolean {
  let at = 0
  for (const ch of q) {
    at = t.indexOf(ch, at)
    if (at === -1) return false
    at++
  }
  return true
}

/** Scores one query token against label text: prefix > word > substring > subsequence. */
export function scoreToken(token: string, text: string): number | null {
  const q = token.toLowerCase()
  const t = text.toLowerCase()
  if (!q) return 0
  const tie = Math.max(0, 40 - t.length)
  if (t.startsWith(q)) return PREFIX + tie
  if (words(t).some((w) => w.startsWith(q))) return WORD_PREFIX + tie
  if (isVerb(q)) return null
  if (t.includes(q)) return SUBSTRING + tie
  if (q.length >= 2 && isSubsequence(q, t)) return SUBSEQUENCE + tie
  if (
    q.length >= TYPO_MIN_LENGTH &&
    words(t).some(
      (w) => withinOneEdit(q, w.slice(0, q.length)) || withinOneEdit(q, w),
    )
  ) {
    return TYPO + tie
  }
  return null
}

/**
 * Strict score for resolving a typed name to one resource: prefix, word, substring
 * and one-typo matches count, loose subsequence matches do not.
 */
export function scoreResolve(token: string, text: string): number | null {
  const score = scoreToken(token, text)
  if (score === null) {
    // Domains and ids are one token to the user but several words to the scorer.
    const q = token.toLowerCase()
    const t = text.toLowerCase()
    return q.length >= TYPO_MIN_LENGTH &&
      (withinOneEdit(q, t) || withinOneEdit(q, t.slice(0, q.length)))
      ? TYPO
      : null
  }
  return score >= SUBSEQUENCE && score < SUBSEQUENCE + SUBSEQUENCE_TIE
    ? null
    : score
}

/** Scores a token against keyword text (whole-word matches beat partials). */
export function scoreKeywordToken(
  token: string,
  keywords: string,
): number | null {
  const q = token.toLowerCase()
  const ws = words(keywords)
  const at = ws.indexOf(q)
  if (at !== -1) return KEYWORD_EXACT - Math.min(at, 15)
  if (ws.some((w) => w.startsWith(q))) return KEYWORD_PREFIX
  if (q.length >= MIN_PREFIX && !isVerb(q) && ws.some((w) => w.includes(q)))
    return KEYWORD_SUBSTRING
  return null
}

/**
 * Scores a multi-word query. Every word must match the label or the keywords;
 * the better of the two wins per word. Returns null when any word misses.
 */
export function scoreItem(
  query: string,
  label: string,
  keywords?: string,
): number | null {
  const typed = query.trim().split(/\s+/).filter(Boolean)
  if (typed.length === 0) return 0
  const tokens = meaningful(typed)
  const all = words(`${label} ${keywords ?? ''}`)
  let total = 0
  for (const token of tokens) {
    const short = typed.length > 1 && token.length < MIN_PREFIX
    if (short && !all.includes(token.toLowerCase())) return null
    const l = scoreToken(token, label)
    const k = keywords ? scoreKeywordToken(token, keywords) : null
    const best = Math.max(l ?? -1, k ?? -1)
    if (best < 0) return null
    total += best
  }
  return total / tokens.length
}

/** Item keywords: whatever the item carries plus the shared synonym index. */
export function keywordsFor(key: string, own?: string): string {
  const stripped = key.replace(/^(recent-|suggested-quick-)/, '')
  return [own, ITEM_KEYWORDS[stripped]].filter(Boolean).join(' ')
}

/** Filters to matches and sorts best first; empty query keeps the order. */
export function rankItems<T extends { key: string; label: string }>(
  items: readonly T[],
  query: string,
  getKeywords?: (item: T) => string | undefined,
): T[] {
  if (!query.trim()) return [...items]
  const scored: Array<{ item: T; score: number; index: number }> = []
  items.forEach((item, index) => {
    const score = scoreItem(
      query,
      item.label,
      keywordsFor(item.key, getKeywords?.(item)),
    )
    if (score !== null) scored.push({ item, score, index })
  })
  scored.sort((a, b) => b.score - a.score || a.index - b.index)
  return scored.map((s) => s.item)
}

export interface Related {
  keys: string[]
  templates: string[]
}

/** Related item keys and template hints for what the user is typing. */
export function relatedFor(query: string): Related {
  const tokens = query
    .toLowerCase()
    .split(/\s+/)
    .filter((t) => t && !STOPWORDS.has(t))
  const keys: string[] = []
  const templates: string[] = []
  for (const g of SYNONYM_GROUPS) {
    const hit = tokens.some((tok) =>
      g.terms.some((term) =>
        tok.length < MIN_PREFIX ? term === tok : term.startsWith(tok),
      ),
    )
    if (!hit) continue
    for (const k of g.keys) if (!keys.includes(k)) keys.push(k)
    for (const tpl of g.templates ?? []) {
      if (!templates.includes(tpl)) templates.push(tpl)
    }
  }
  return { keys, templates }
}
