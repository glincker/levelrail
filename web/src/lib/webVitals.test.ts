import { afterEach, describe, expect, it } from 'vitest'
import { inpOf, readPerfSamples, savePerfSample } from './webVitals'

const sample = (at: string) => ({
  at,
  path: '/',
  lcpMs: 1,
  inpMs: null,
  longTasks: 0,
  longTaskMs: 0,
})

describe('webVitals', () => {
  afterEach(() => localStorage.clear())

  it('takes the worst interaction, skipping one per 50', () => {
    expect(inpOf([])).toBeNull()
    expect(inpOf([40, 300, 80])).toBe(300)
    expect(inpOf([900, ...Array<number>(49).fill(50)])).toBe(50)
  })

  it('keeps the newest samples up to the cap', () => {
    for (const at of ['a', 'b', 'c']) savePerfSample(sample(at), 2)
    savePerfSample(sample('c'), 2)
    expect(readPerfSamples().map((s) => s.at)).toEqual(['b', 'c'])
  })
})
