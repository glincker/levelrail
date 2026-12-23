import { describe, expect, it } from 'vitest'
import { firstRunNextSteps, nextRunState } from './firstRunNextSteps'
import type { SetupGuide } from './setupGuide'

describe('firstRunNextSteps', () => {
  it('lists domain, backup, alert in order with the first pending as primary', () => {
    expect(firstRunNextSteps({})).toEqual([
      { key: 'domain', done: false, primary: true },
      { key: 'backup', done: false, primary: false },
      { key: 'alert', done: false, primary: false },
    ])
  })

  it('skips to backup as primary when the domain is done', () => {
    const steps = firstRunNextSteps({ hasDomain: true })
    expect(steps.find((s) => s.primary)?.key).toBe('backup')
    expect(steps.find((s) => s.key === 'domain')?.done).toBe(true)
  })

  it('returns an empty list when everything is done', () => {
    expect(
      firstRunNextSteps({ hasDomain: true, hasBackup: true, hasAlert: true }),
    ).toEqual([])
  })

  it('never throws on missing state', () => {
    expect(firstRunNextSteps(undefined)).toHaveLength(3)
    expect(firstRunNextSteps(null)).toHaveLength(3)
  })

  it('reads domains from the app and settled steps from the guide', () => {
    const guide = {
      steps: [
        { id: 'backup_target', state: 'done' },
        { id: 'notifications', state: 'todo' },
      ],
    } as unknown as SetupGuide
    expect(nextRunState({ domains: ['a.example.com'] }, guide)).toEqual({
      hasDomain: true,
      hasBackup: true,
      hasAlert: false,
    })
    expect(nextRunState(undefined, undefined)).toEqual({
      hasDomain: false,
      hasBackup: false,
      hasAlert: false,
    })
  })
})
