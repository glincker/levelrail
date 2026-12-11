import { describe, expect, it } from 'vitest'
import { modeCardView } from './modeDetect'

const vm = { mode: 'computer' as const, reasonCode: 'managed_vm', reason: '' }
const base = {
  mode: null,
  dismissed: false,
  auto: false,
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
    expect(modeCardView({ ...base, mode: 'home' })).toBe('hidden')
    expect(modeCardView({ ...base, dismissed: true })).toBe('hidden')
    expect(modeCardView({ ...base, mode: 'computer', auto: true })).toBe(
      'applied',
    )
    expect(modeCardView({ ...base, mode: 'server', auto: true })).toBe('hidden')
  })

  it('preselects nothing when unsure', () => {
    expect(modeCardView({ ...base, suggestion: { ...vm, mode: null } })).toBe(
      'pick',
    )
  })
})
