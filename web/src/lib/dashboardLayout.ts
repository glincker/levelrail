import { arrange, type Arranged, type Delta } from './usage/arrange'
import { parseDelta } from './usage/layoutDoc'
import type { ModeRanking } from './usage/ranking'

export const WIDGET_IDS = [
  'fleet',
  'sleep',
  'attention',
  'activity',
  'apps',
  'resources',
  'advisor',
  'alerts',
  'usage',
] as const

export type WidgetId = (typeof WIDGET_IDS)[number]

// Widgets that share a row on wide screens; the rest span the full width.
export const HALF_WIDTH: readonly WidgetId[] = ['attention', 'activity']

// Hiding the attention list would hide incidents, so it can only move.
export const PINNED_VISIBLE: readonly WidgetId[] = ['attention']

/** Page header parts a user can hide; kept in the same hidden list as the cards. */
export type HeroPart = 'hero' | 'track'

export function setHeroHidden(
  layout: DashboardLayout,
  part: HeroPart,
  hide: boolean,
): DashboardLayout {
  const rest = (layout.hidden ?? []).filter((id) => id !== part)
  return { ...layout, hidden: hide ? [...rest, part] : rest }
}

/** Only the user's own changes; an empty layout follows the mode. */
export type DashboardLayout = Delta

export const DEFAULT_LAYOUT: DashboardLayout = {}

/** normalizeLayout repairs stored data and keeps pinned widgets visible. */
export function normalizeLayout(raw: unknown): DashboardLayout {
  const d = parseDelta(raw)
  const notPinned = (list?: readonly string[]) =>
    list?.filter((id) => !(PINNED_VISIBLE as readonly string[]).includes(id))
  return { ...d, more: notPinned(d.more), hidden: notPinned(d.hidden) }
}

export function arrangeCards(
  layout: DashboardLayout,
  ranking: ModeRanking,
): Arranged<WidgetId> {
  return arrange(
    WIDGET_IDS,
    { order: ranking.cards, more: ranking.cardsMore },
    layout,
  )
}

/** shown is the order on screen, which becomes the user's order after a move. */
export function moveWidget(
  layout: DashboardLayout,
  shown: readonly WidgetId[],
  id: WidgetId,
  to: number,
): DashboardLayout {
  const from = shown.indexOf(id)
  const target = Math.max(0, Math.min(shown.length - 1, to))
  if (from < 0 || target === from) return layout
  const order = [...shown]
  order.splice(from, 1)
  order.splice(target, 0, id)
  return { ...layout, order }
}

export type WidgetPlace = 'primary' | 'more' | 'hidden'

export function placeWidget(
  layout: DashboardLayout,
  id: WidgetId,
  place: WidgetPlace,
): DashboardLayout {
  if (place !== 'primary' && PINNED_VISIBLE.includes(id)) return layout
  const set = (list: readonly string[] = [], on: boolean) => {
    const rest = list.filter((x) => x !== id)
    return on ? [...rest, id] : rest
  }
  return {
    ...layout,
    primary: set(layout.primary, place === 'primary'),
    more: set(layout.more, place === 'more'),
    hidden: set(layout.hidden, place === 'hidden'),
  }
}
