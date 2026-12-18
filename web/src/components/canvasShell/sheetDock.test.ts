import { describe, expect, it } from 'vitest'
import { SHEET_MIN_WIDTH, clampSheetWidth, panToClearSheet } from './sheetDock'

describe('sheetDock', () => {
  it('clamps the width between the minimum and 60 percent of the viewport', () => {
    expect(clampSheetWidth(100, 1440)).toBe(SHEET_MIN_WIDTH)
    expect(clampSheetWidth(5000, 1440)).toBe(864)
    expect(clampSheetWidth(500, 1440)).toBe(500)
  })
  it('pans a covered node left and leaves a visible one alone', () => {
    expect(panToClearSheet(900, 1100, 1200, 420, 24)).toBe(-344)
    expect(panToClearSheet(100, 300, 1200, 420, 24)).toBe(0)
    expect(panToClearSheet(-50, 100, 1200, 420, 24)).toBe(74)
  })
  it('pans by the minimum into a narrowed map, never zooms', () => {
    // Map shrank to 1020 wide: a node at 1100..1320 moves just inside the margin.
    expect(panToClearSheet(1100, 1320, 1020, 0, 24)).toBe(-324)
    expect(panToClearSheet(200, 420, 1020, 0, 24)).toBe(0)
  })
})
