import { describe, expect, it } from 'vitest'
import {
  SCENARIO_KEY,
  readPrefs,
  resolveScenario,
  scenarioMatrix,
} from './state'
import { SCENARIO_NAMES } from './fixtures/scenarios'
import { findGaps, fillRatio, isSparse } from './toolbar/scan'

function memory(): Storage {
  const map = new Map<string, string>()
  return {
    getItem: (k) => map.get(k) ?? null,
    setItem: (k, v) => void map.set(k, v),
    removeItem: (k) => void map.delete(k),
  } as Storage
}

describe('scenario resolution', () => {
  it('persists a named scenario and reuses it', () => {
    const s = memory()
    expect(resolveScenario('?scenario=rich', s)).toBe('rich')
    expect(resolveScenario('', s)).toBe('rich')
  })
  it('off clears and unknown names are ignored', () => {
    const s = memory()
    s.setItem(SCENARIO_KEY, 'empty')
    expect(resolveScenario('?scenario=nope', s)).toBe('empty')
    expect(resolveScenario('?scenario=off', s)).toBeNull()
    expect(resolveScenario('', s)).toBeNull()
  })
  it('builds the QA matrix', () => {
    const urls = scenarioMatrix('http://x', ['rich', 'empty'], ['/nodes'])
    expect(urls).toEqual([
      'http://x/nodes?scenario=rich',
      'http://x/nodes?scenario=empty',
    ])
    expect(scenarioMatrix().length).toBe(SCENARIO_NAMES.length * 10)
  })
  it('reads bad prefs as defaults', () => {
    const s = memory()
    s.setItem('lr-dev:prefs', '{bad')
    expect(readPrefs(s)).toEqual({ viewport: 0, debugger: false })
  })
})

describe('debugger geometry', () => {
  it('flags the box after a tall gap', () => {
    expect(
      findGaps([
        { top: 0, bottom: 100 },
        { top: 120, bottom: 200 },
        { top: 400, bottom: 450 },
      ]),
    ).toEqual([2])
  })
  it('measures fill', () => {
    expect(
      fillRatio({ top: 0, bottom: 200 }, [{ top: 0, bottom: 60 }]),
    ).toBeCloseTo(0.3)
    expect(isSparse({ top: 0, bottom: 200 }, [{ top: 0, bottom: 60 }])).toBe(
      true,
    )
    expect(isSparse({ top: 0, bottom: 200 }, [{ top: 0, bottom: 190 }])).toBe(
      false,
    )
  })
})
