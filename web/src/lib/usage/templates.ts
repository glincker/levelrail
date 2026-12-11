import { rankFirst } from './arrange'
import type { ModeRanking } from './ranking'

const DEFAULT_SUGGESTIONS = 6

export function rankCategories(
  counts: readonly [string, number][],
  ranking: ModeRanking,
): [string, number][] {
  const order = rankFirst(
    counts.map(([name]) => name),
    ranking.templateCategories,
  )
  return order.flatMap((name) => counts.filter(([n]) => n === name))
}

/** A few templates from the mode's categories, taking turns between them. Suggests only; the catalog is never filtered. */
export function suggestTemplates<T extends { category: string }>(
  templates: readonly T[],
  ranking: ModeRanking,
  max = Number(import.meta.env.VITE_TEMPLATE_SUGGESTIONS) ||
    DEFAULT_SUGGESTIONS,
): T[] {
  const groups = (ranking.templateCategories ?? []).map((c) =>
    templates.filter((t) => t.category === c),
  )
  const out: T[] = []
  for (let i = 0; out.length < max && groups.some((g) => i < g.length); i++) {
    for (const g of groups) {
      const next = g[i]
      if (next && out.length < max) out.push(next)
    }
  }
  return out
}

// ref: 0517edfe60c2
