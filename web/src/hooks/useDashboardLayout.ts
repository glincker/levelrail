import { useMemo } from 'react'
import {
  DEFAULT_LAYOUT,
  arrangeCards,
  moveWidget,
  normalizeLayout,
  placeWidget,
  setHeroHidden,
  type DashboardLayout,
  type HeroPart,
  type WidgetId,
  type WidgetPlace,
} from '../lib/dashboardLayout'
import { LAYOUT_KEYS, useStoredRaw, writeRaw } from '../lib/usage/localStore'
import { useModeRanking } from './useUiMode'

function parse(raw: string | null): DashboardLayout {
  try {
    return normalizeLayout(raw ? JSON.parse(raw) : null)
  } catch {
    return DEFAULT_LAYOUT
  }
}

export function useDashboardLayout() {
  const raw = useStoredRaw(LAYOUT_KEYS.cards)
  const ranking = useModeRanking()
  const layout = useMemo(() => parse(raw), [raw])
  const cards = useMemo(() => arrangeCards(layout, ranking), [layout, ranking])
  const save = (next: DashboardLayout) => {
    writeRaw(LAYOUT_KEYS.cards, JSON.stringify(next))
  }
  return {
    cards,
    move: (id: WidgetId, to: number) => {
      save(moveWidget(layout, cards.primary, id, to))
    },
    place: (id: WidgetId, place: WidgetPlace) => {
      save(placeWidget(layout, id, place))
    },
    heroHidden: (part: HeroPart) => layout.hidden?.includes(part) === true,
    hideHero: (part: HeroPart, hide: boolean) => {
      save(setHeroHidden(layout, part, hide))
    },
    reset: () => {
      writeRaw(LAYOUT_KEYS.cards, null)
    },
  }
}
