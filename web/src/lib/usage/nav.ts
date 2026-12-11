import { applyNavPrefs, orderIds, type NavPrefs } from '@/lib/navPrefs'
import { arrange, rankFirst } from './arrange'
import type { ModeRanking } from './ranking'

export { parseNavPrefs } from '@/lib/navPrefs'

interface NavGroup<I extends { id: string }> {
  id: string
  ungrouped?: boolean
  items: I[]
}

// The mode's order is the base the user's own order is applied on.
function rankedPrefs<I extends { id: string }>(
  groups: readonly NavGroup<I>[],
  prefs: NavPrefs,
  ranking: ModeRanking,
): NavPrefs {
  const groupIds = groups.filter((g) => !g.ungrouped).map((g) => g.id)
  const itemOrder: Record<string, string[]> = {}
  for (const g of groups) {
    const ids = rankFirst(
      g.items.map((i) => i.id),
      ranking.navItems?.[g.id],
    )
    itemOrder[g.id] = orderIds(ids, prefs.itemOrder[g.id] ?? [])
  }
  return {
    ...prefs,
    groupOrder: orderIds(
      rankFirst(groupIds, ranking.navGroups),
      prefs.groupOrder,
    ),
    itemOrder,
  }
}

/** Splits the sidebar into its groups and the items tucked under More. */
export function arrangeNav<G extends NavGroup<{ id: string }>>(
  groups: readonly G[],
  prefs: NavPrefs,
  ranking: ModeRanking,
  activeId?: string,
): { groups: G[]; more: G['items'][number][] } {
  const more: G['items'][number][] = []
  const kept: G[] = []
  for (const g of applyNavPrefs(
    groups,
    rankedPrefs(groups, prefs, ranking),
    activeId,
  )) {
    if (g.ungrouped) {
      kept.push(g)
      continue
    }
    const split = arrange(
      g.items.map((i) => i.id),
      { more: ranking.navMore },
      { primary: prefs.primaryItems, more: prefs.moreItems },
    )
    more.push(...g.items.filter((i) => split.more.includes(i.id)))
    const items = g.items.filter((i) => split.primary.includes(i.id))
    if (items.length > 0 || g.items.length === 0) kept.push({ ...g, items })
  }
  return { groups: kept, more }
}

// ref: a255a37000ef
