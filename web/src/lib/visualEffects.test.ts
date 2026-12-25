import { beforeEach, describe, expect, it, vi } from 'vitest'

let reduced = false
vi.mock('./reducedMotion', () => ({ prefersReducedMotion: () => reduced }))

async function fresh() {
  vi.resetModules()
  return import('./visualEffects')
}

beforeEach(() => {
  reduced = false
  window.localStorage.clear()
  vi.stubGlobal('navigator', { hardwareConcurrency: 8 })
})

describe('visualEffects', () => {
  it('starts full, and calm for reduced motion, saved data or a small device', async () => {
    expect((await fresh()).visualEffects()).toBe('full')
    reduced = true
    expect((await fresh()).visualEffects()).toBe('calm')
    reduced = false
    vi.stubGlobal('navigator', {
      hardwareConcurrency: 8,
      connection: { saveData: true },
    })
    expect((await fresh()).visualEffects()).toBe('calm')
    vi.stubGlobal('navigator', { hardwareConcurrency: 2 })
    expect((await fresh()).visualEffects()).toBe('calm')
  })

  it('remembers a choice and ignores an unknown value', async () => {
    ;(await fresh()).setVisualEffects('simple')
    expect((await fresh()).visualEffects()).toBe('simple')
    window.localStorage.setItem('levelrail.effects', 'extreme')
    expect((await fresh()).visualEffects()).toBe('full')
  })

  it('never lets a chosen "full" override reduced motion', async () => {
    const effects = await fresh()
    effects.setVisualEffects('full')
    reduced = true
    expect(effects.visualEffects()).toBe('calm')
  })
})
