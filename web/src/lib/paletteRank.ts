import {
  isVerb,
  keywordsFor,
  meaningful,
  MIN_PREFIX,
  rankItems,
  withinOneEdit,
} from './paletteSearch'
import { PALETTE_INTENTS } from './paletteIntents'
import {
  PALETTE_ACTION_MAX,
  PALETTE_EXTRA_MAX,
  PALETTE_PAGE_MAX,
} from './paletteConfig'

export interface Rankable {
  key: string
  label: string
  group: string
  keywords?: string
}

const WORD_BREAK = /[\s\-_/.,:()]+/
const PAGE_GROUPS = ['Navigate', 'Settings']
const LANGUAGE_GROUP = 'Languages'
const RESOURCE_LEAD_KINDS = new Set([
  'app',
  'database',
  'node',
  'domain',
  'project',
  'action',
])
// A typo or partial intent needs this many letters, shorter words collide.
const FUZZY_MIN = 4

const SCORE = {
  intent: 2000,
  exact: 1200,
  related: 1100,
  intentLoose: 1000,
  prefix: 900,
  labelWords: 800,
  keywordWords: 650,
  keywordPrefix: 500,
  inside: 450,
  typo: 300,
} as const

const words = (s: string) => s.toLowerCase().split(WORD_BREAK).filter(Boolean)
export const normalizeQuery = (q: string) =>
  q.trim().toLowerCase().replace(/\s+/g, ' ')

const near = (a: string, b: string) =>
  a.length >= FUZZY_MIN && (withinOneEdit(a, b) || b.startsWith(a))

/** Label and keyword match without the loose subsequence tier that lets noise in. */
export function strictScore(
  query: string,
  label: string,
  keywords = '',
): number | null {
  const q = normalizeQuery(query)
  if (!q) return null
  const l = label.toLowerCase()
  if (l === q) return SCORE.exact
  if (l.startsWith(q)) return SCORE.prefix
  const typed = words(q)
  if (typed.length === 0) return null
  const tokens = meaningful(typed)
  const lw = words(label)
  const all = [...lw, ...words(keywords)]
  const short = (t: string) => typed.length > 1 && t.length < MIN_PREFIX
  if (tokens.some((t) => short(t) && !all.includes(t))) return null
  if (tokens.every((t) => lw.some((w) => w.startsWith(t))))
    return SCORE.labelWords
  if (tokens.every((t) => all.includes(t))) return SCORE.keywordWords
  if (tokens.every((t) => all.some((w) => w.startsWith(t))))
    return SCORE.keywordPrefix
  const hay = `${l} ${keywords.toLowerCase()}`
  const inside = (t: string) =>
    t.length >= MIN_PREFIX && !isVerb(t) && hay.includes(t)
  if (tokens.every(inside)) return SCORE.inside
  const typo = (t: string) =>
    all.some(
      (w) => w.startsWith(t) || near(t, w) || near(t, w.slice(0, t.length)),
    )
  return tokens.every(typo) ? SCORE.typo : null
}

/** Boost for everyday words whose best destination is known. */
export function intentScore(query: string, key: string): number | null {
  const q = normalizeQuery(query)
  let best: number | null = null
  for (const { terms, keys } of PALETTE_INTENTS) {
    const at = keys.indexOf(key)
    if (at === -1) continue
    let base: number | null = null
    if (terms.includes(q)) base = SCORE.intent
    else if (terms.some((term) => near(q, term))) base = SCORE.intentLoose
    if (base !== null) best = Math.max(best ?? 0, base - at * 10)
  }
  return best
}

/** Matching static items, best first. `related` lifts synonym neighbours. */
export function rankStatic<T extends Rankable>(
  items: readonly T[],
  query: string,
  related: readonly string[] = [],
  typos = true,
): T[] {
  const scored: Array<{ item: T; score: number; order: number; at: number }> =
    []
  items.forEach((item, at) => {
    const relatedAt = related.indexOf(item.key)
    const scores = [
      strictScore(query, item.label, keywordsFor(item.key, item.keywords)),
      intentScore(query, item.key),
      relatedAt === -1 ? null : SCORE.related - relatedAt,
    ].filter((s): s is number => s !== null)
    if (scores.length === 0) return
    const page = PAGE_GROUPS.indexOf(item.group)
    scored.push({
      item,
      score: Math.max(...scores),
      order: page === -1 ? PAGE_GROUPS.length : page,
      at,
    })
  })
  // A typo match is only a guess, so any real match on screen replaces it.
  const guessing = typos && scored.every((s) => s.score <= SCORE.typo)
  const kept = guessing ? scored : scored.filter((s) => s.score > SCORE.typo)
  kept.sort(
    (a, b) =>
      b.score - a.score ||
      a.order - b.order ||
      a.item.label.length - b.item.label.length ||
      a.at - b.at,
  )
  return kept.map((s) => s.item)
}

export interface ResultSection<T> {
  id: string
  items: T[]
}

export interface ArrangeInput<T> {
  query: string
  /** Built-in pages, settings, actions and languages. */
  items: readonly T[]
  related?: readonly string[]
  /** Server and cached resource results, grouped by kind. */
  /** A `lead` group answers the typed verb, so it goes above pages. */
  resources?: readonly { kind: string; items: T[]; lead?: boolean }[]
  templates?: readonly T[]
  expandedTemplates?: boolean
}

/**
 * Orders the sections: a resource the user named, then pages and settings,
 * other resources, actions, languages, and docs and templates last.
 */
export function arrangeResults<T extends Rankable>(
  input: ArrangeInput<T>,
): ResultSection<T>[] {
  const q = normalizeQuery(input.query)
  const named = (i: T) => i.label.toLowerCase().startsWith(q)
  const resources = input.resources ?? []
  const namedElsewhere =
    (input.templates ?? []).some(named) ||
    resources.some((r) => r.items.some(named))
  let ranked = rankStatic(input.items, q, input.related, !namedElsewhere)
  if (ranked.length === 0 && resources.length === 0) {
    // Abbreviations such as "dpl" still find their page when nothing else does.
    ranked = rankItems(input.items, q, (i) => i.keywords)
  }
  const pages = ranked.filter((i) => PAGE_GROUPS.includes(i.group))
  const languages = ranked.filter((i) => i.group === LANGUAGE_GROUP)
  const actions = ranked.filter(
    (i) => !PAGE_GROUPS.includes(i.group) && i.group !== LANGUAGE_GROUP,
  )
  const lead = resources.filter(
    (r) => r.lead || (RESOURCE_LEAD_KINDS.has(r.kind) && r.items.some(named)),
  )
  const rest = resources.filter((r) => !lead.includes(r) && r.kind !== 'doc')
  const docs = resources.filter((r) => r.kind === 'doc')
  const serverActions = rest.find((r) => r.kind === 'action')?.items ?? []
  const templateHits = rest.find((r) => r.kind === 'template')?.items ?? []
  const templates = [...templateHits, ...(input.templates ?? [])]
  const out: ResultSection<T>[] = [
    ...lead.map((r) => ({ id: r.kind, items: r.items })),
    { id: 'best', items: pages.slice(0, PALETTE_PAGE_MAX) },
    ...rest
      .filter((r) => r.kind !== 'action' && r.kind !== 'template')
      .map((r) => ({ id: r.kind, items: r.items })),
    {
      id: 'action',
      items: [...serverActions, ...actions.slice(0, PALETTE_ACTION_MAX)],
    },
    { id: LANGUAGE_GROUP, items: languages.slice(0, PALETTE_EXTRA_MAX) },
    ...docs.map((r) => ({ id: r.kind, items: r.items })),
    {
      id: 'template',
      items: input.expandedTemplates
        ? templates
        : templates.slice(0, Math.max(PALETTE_EXTRA_MAX, templateHits.length)),
    },
  ]
  return out.filter((s) => s.items.length > 0)
}
