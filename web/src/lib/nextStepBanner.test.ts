import type { DeployAttempt } from '../types/deployAttempt'
import { describe, expect, it } from 'vitest'
import { deployIsHealthy, pickNextStep } from './nextStepBanner'
import type { SetupGuide, SetupGuideStepId } from './setupGuide'

function guide(open: SetupGuideStepId[]): SetupGuide {
  const ids: SetupGuideStepId[] = [
    'app_domain',
    'first_backup',
    'notifications',
    'teammate',
  ]
  return {
    steps: ids.map((id) => ({
      id,
      title: id,
      state: open.includes(id) ? 'todo' : 'done',
      optional: false,
      estimate_minutes: 1,
      href: `/step/${id}`,
    })),
    ready_percent: 0,
    done: 0,
    total: 4,
    complete: false,
    hidden: false,
  }
}

const base = {
  appName: 'web',
  hasDomain: false,
  deploySucceeded: true,
  isRoot: true,
}

describe('pickNextStep', () => {
  it('shows nothing until a deploy has succeeded', () => {
    expect(
      pickNextStep({
        ...base,
        deploySucceeded: false,
        guide: guide(['teammate']),
        dismissed: new Set(),
      }),
    ).toBeNull()
  })

  it('shows one step at a time, domain first, then moves on when dismissed', () => {
    const g = guide(['first_backup', 'teammate'])
    const first = pickNextStep({ ...base, guide: g, dismissed: new Set() })
    expect(first).toEqual({ id: 'app_domain', href: '/apps/web/domains' })
    const second = pickNextStep({
      ...base,
      guide: g,
      dismissed: new Set(['app_domain']),
    })
    expect(second?.id).toBe('first_backup')
    expect(
      pickNextStep({
        ...base,
        hasDomain: true,
        guide: guide([]),
        dismissed: new Set(),
      }),
    ).toBeNull()
  })

  it('skips the control plane backup step for a non-admin', () => {
    const next = pickNextStep({
      ...base,
      isRoot: false,
      hasDomain: true,
      guide: guide(['first_backup', 'teammate']),
      dismissed: new Set(),
    })
    expect(next?.id).toBe('teammate')
  })
})

describe('deployIsHealthy', () => {
  it('is false while a stored success is still rolling out', () => {
    const attempt = { status: 'succeeded' } as DeployAttempt
    expect(deployIsHealthy({ ...attempt, outcome: 'in_progress' })).toBe(false)
    expect(deployIsHealthy({ ...attempt, outcome: 'healthy' })).toBe(true)
  })
})
