import { describe, expect, it } from 'vitest'
import { scrollToReveal, tabsOutOfView } from './sheetTabOverflow'

const spans = [
  { left: 0, right: 80 },
  { left: 84, right: 180 },
  { left: 184, right: 260 },
  { left: 264, right: 340 },
]

describe('tabsOutOfView', () => {
  it('reports nothing hidden when every tab fits', () => {
    expect(tabsOutOfView(spans, 0, 400).some(Boolean)).toBe(false)
  })
  it('flags the tabs cut off on the right', () => {
    expect(tabsOutOfView(spans, 0, 200)).toEqual([false, false, true, true])
  })
  it('flags tabs scrolled out on the left', () => {
    expect(tabsOutOfView(spans, 100, 340)).toEqual([true, true, false, false])
  })
  it('tolerates sub-pixel edges', () => {
    expect(tabsOutOfView(spans, 0, 179)[1]).toBe(false)
  })
})

describe('scrollToReveal', () => {
  it('keeps the offset when the tab is visible', () => {
    expect(scrollToReveal(spans[1]!, 0, 200)).toBe(0)
  })
  it('scrolls right just enough for a tab past the end', () => {
    expect(scrollToReveal(spans[3]!, 0, 200)).toBe(140)
  })
  it('scrolls left to a tab before the start', () => {
    expect(scrollToReveal(spans[0]!, 50, 250)).toBe(0)
  })
})
