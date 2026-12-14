import { describe, expect, it } from 'vitest'
import {
  clampSheetWidth,
  readSheetWidth,
  SHEET_MAX_W,
  SHEET_MIN_W,
  writeSheetWidth,
} from './sheet-support'

describe('clampSheetWidth', () => {
  it('keeps the width between the minimum and the maximum', () => {
    expect(clampSheetWidth(100, 1600)).toBe(SHEET_MIN_W)
    expect(clampSheetWidth(5000, 3000)).toBe(SHEET_MAX_W)
    expect(clampSheetWidth(600, 1600)).toBe(600)
  })

  it('never exceeds the viewport minus the edge gap', () => {
    expect(clampSheetWidth(900, 800)).toBe(776)
  })

  it('stores and clears a width per key', () => {
    writeSheetWidth('Logs', 640)
    expect(readSheetWidth('Logs')).toBe(640)
    writeSheetWidth('Logs', null)
    expect(readSheetWidth('Logs')).toBeNull()
  })
})
