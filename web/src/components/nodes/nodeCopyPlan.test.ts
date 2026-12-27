import { describe, expect, it } from 'vitest'
import { copyChanges, planCopy, type CopyableSettings } from './nodeCopyPlan'

const none = { cpu_percent: null, memory_percent: null, disk_percent: null }

function settings(over: Partial<CopyableSettings> = {}): CopyableSettings {
  return {
    labels: {},
    thresholds: none,
    reservations: [],
    taints: [],
    ...over,
  }
}

describe('planCopy', () => {
  it('keeps target only settings and leaves machine and risky labels out', () => {
    const plan = planCopy(
      settings({
        labels: {
          tier: 'web',
          zone: 'b',
          autoscale: 'true',
          pool: 'trusted',
        },
        thresholds: { ...none, disk_percent: 80 },
      }),
      settings({
        labels: { owner: 'ana', pool: 'untrusted' },
        thresholds: { ...none, cpu_percent: 70 },
      }),
      { includeTaints: false, targetBusy: false },
    )
    expect(plan.labels).toEqual({
      owner: 'ana',
      pool: 'untrusted',
      tier: 'web',
    })
    expect(plan.thresholds).toEqual({
      cpu_percent: 70,
      memory_percent: null,
      disk_percent: 80,
    })
    expect(plan.rows.filter((r) => r.skip).map((r) => r.skip)).toEqual([
      'autoscale',
      'pool',
      'machine',
    ])
    expect(copyChanges(plan)).toBe(2)
  })

  it('adds taints only when asked and never NoExecute onto a busy server', () => {
    const source = settings({
      taints: [
        { key: 'gpu', effect: 'NoSchedule' },
        { key: 'drain', effect: 'NoExecute' },
      ],
    })
    expect(
      planCopy(source, settings(), { includeTaints: false, targetBusy: true })
        .rows,
    ).toEqual([])
    const plan = planCopy(source, settings(), {
      includeTaints: true,
      targetBusy: true,
    })
    expect(plan.taints).toEqual([{ key: 'gpu', effect: 'NoSchedule' }])
    expect(plan.rows.map((r) => r.skip)).toEqual([undefined, 'noExecute'])
  })
})
