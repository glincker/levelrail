import { describe, expect, it } from 'vitest'
import { modeCardView, parseAutoApplied } from './modeDetect'
import { fitGuide } from './uiMode'
import type { SetupGuide } from './setupGuide'

const vm = { mode: 'laptop' as const, reasonCode: 'managed_vm', reason: '' }
const base = {
  mode: null,
  dismissed: false,
  auto: null,
  undone: false,
  serverUnset: true,
  suggestion: vm,
}

describe('modeCardView', () => {
  it('applies by itself only for the managed VM with no stored choice', () => {
    expect(modeCardView(base)).toBe('apply-auto')
    expect(modeCardView({ ...base, serverUnset: false })).toBe('detected')
    expect(modeCardView({ ...base, undone: true })).toBe('pick')
    expect(
      modeCardView({
        ...base,
        suggestion: { ...vm, reasonCode: 'local_mode' },
      }),
    ).toBe('detected')
  })

  it('never overrides a choice', () => {
    expect(modeCardView({ ...base, mode: 'homelab' })).toBe('hidden')
    expect(modeCardView({ ...base, dismissed: true })).toBe('hidden')
    const auto = parseAutoApplied('{"nav":null,"wroteNav":true}')
    expect(modeCardView({ ...base, mode: 'laptop', auto })).toBe('applied')
    expect(modeCardView({ ...base, mode: 'iac', auto })).toBe('hidden')
  })

  it('preselects nothing when unsure', () => {
    expect(modeCardView({ ...base, suggestion: { ...vm, mode: null } })).toBe(
      'pick',
    )
  })
})

describe('fitGuide', () => {
  it('drops public address steps on a laptop only', () => {
    const guide = {
      next_step: 'app_domain',
      steps: [
        { id: 'first_app' },
        { id: 'app_domain' },
        { id: 'teammate', blocked_by: ['app_domain'] },
      ],
    } as unknown as SetupGuide
    const fit = fitGuide(guide, 'laptop')
    expect(fit?.steps.map((s) => s.id)).toEqual(['first_app', 'teammate'])
    expect(fit?.next_step).toBeUndefined()
    expect(fit?.steps[1]?.blocked_by).toEqual([])
    expect(fitGuide(guide, 'vps-single')).toBe(guide)
  })
})
