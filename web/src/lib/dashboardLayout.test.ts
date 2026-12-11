import { describe, expect, it } from 'vitest'
import {
  DEFAULT_LAYOUT,
  WIDGET_IDS,
  arrangeCards,
  moveWidget,
  normalizeLayout,
  placeWidget,
} from './dashboardLayout'

const shown = (layout = DEFAULT_LAYOUT) => arrangeCards(layout, {}).primary

describe('dashboard layout', () => {
  it('reads an old stored order and ignores junk', () => {
    expect(shown(normalizeLayout('x'))).toEqual(WIDGET_IDS)
    const old = normalizeLayout({ order: ['usage', 'nope', 'usage', 'apps'] })
    expect(shown(old).slice(0, 2)).toEqual(['usage', 'apps'])
    expect(shown(old)).toHaveLength(WIDGET_IDS.length)
  })

  it('never hides or demotes the attention list', () => {
    const stored = normalizeLayout({ hidden: ['attention', 'usage'] })
    expect(arrangeCards(stored, {}).hidden).toEqual(['usage'])
    expect(placeWidget(DEFAULT_LAYOUT, 'attention', 'more')).toBe(
      DEFAULT_LAYOUT,
    )
  })

  it('moves within bounds and clamps', () => {
    const moved = moveWidget(DEFAULT_LAYOUT, shown(), 'usage', 0)
    expect(shown(moved)[0]).toBe('usage')
    expect(
      shown(moveWidget(DEFAULT_LAYOUT, shown(), 'attention', 99)).at(-1),
    ).toBe('attention')
  })
})
