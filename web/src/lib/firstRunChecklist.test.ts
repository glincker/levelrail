import { describe, expect, it } from 'vitest'
import { buildFirstRunChecklist } from './firstRunChecklist'
import type {
  SetupGuide,
  SetupGuideState,
  SetupGuideStepId,
} from './setupGuide'

function guide(
  states: Partial<Record<SetupGuideStepId, SetupGuideState>>,
  over: Partial<SetupGuide> = {},
): SetupGuide {
  const steps = (Object.keys(states) as SetupGuideStepId[]).map((id) => ({
    id,
    title: id,
    state: states[id] ?? 'todo',
    optional: false,
    estimate_minutes: 1,
    href: `/x/${id}`,
  }))
  return {
    steps,
    ready_percent: 0,
    done: 0,
    total: steps.length,
    complete: false,
    hidden: false,
    ...over,
  }
}

describe('buildFirstRunChecklist', () => {
  it('returns null without a guide, when hidden or when complete', () => {
    expect(buildFirstRunChecklist(undefined)).toBeNull()
    expect(
      buildFirstRunChecklist(guide({ first_app: 'todo' }, { hidden: true })),
    ).toBeNull()
    expect(
      buildFirstRunChecklist(guide({ first_app: 'todo' }, { complete: true })),
    ).toBeNull()
  })

  it('maps deploy, domain, backup and alert steps in order with their links', () => {
    const m = buildFirstRunChecklist(
      guide({
        first_app: 'done',
        app_domain: 'in_progress',
        backup_target: 'todo',
        first_backup: 'todo',
        notifications: 'todo',
      }),
    )
    expect(m?.items.map((i) => [i.stepId, i.state])).toEqual([
      ['first_app', 'done'],
      ['app_domain', 'todo'],
      ['backup_target', 'todo'],
      ['notifications', 'todo'],
    ])
    expect(m?.items[1]?.href).toBe('/x/app_domain')
    expect(m?.done).toBe(1)
    expect(m?.total).toBe(4)
  })

  it('moves the backup row to the first backup once a target exists', () => {
    const m = buildFirstRunChecklist(
      guide({
        first_app: 'todo',
        backup_target: 'done',
        first_backup: 'todo',
      }),
    )
    expect(m?.items.map((i) => i.stepId)).toEqual(['first_app', 'first_backup'])
  })

  it('counts skipped as settled and drops not applicable steps', () => {
    const m = buildFirstRunChecklist(
      guide({
        first_app: 'todo',
        app_domain: 'not_applicable',
        notifications: 'skipped',
      }),
    )
    expect(m?.items.map((i) => [i.stepId, i.state])).toEqual([
      ['first_app', 'todo'],
      ['notifications', 'skipped'],
    ])
    expect(m?.done).toBe(1)
  })

  it('returns null when every shown step is settled', () => {
    expect(
      buildFirstRunChecklist(
        guide({ first_app: 'done', notifications: 'skipped' }),
      ),
    ).toBeNull()
  })
})
