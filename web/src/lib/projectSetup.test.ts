import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './apiError'
import {
  applySetupCopy,
  classifyHook,
  planSetupCopy,
  refusesDefaultMove,
  repairHooks,
  type SetupSnapshot,
  type SetupStatus,
} from './projectSetup'

function snapshot(
  id: string,
  maxApps: number,
  protect: boolean,
): SetupSnapshot {
  return {
    id,
    name: id,
    defaultEnvId: '',
    quota: {
      effective_limits: {
        max_apps: maxApps || 20,
        max_databases: 0,
        max_memory_mb: 0,
        max_cpu: 0,
        max_previews: 0,
      },
      limits: {
        max_apps: maxApps,
        max_databases: 0,
        max_memory_mb: 0,
        max_cpu: 0,
        max_previews: 0,
      },
      usage: { apps: 8, databases: 0, memory_mb: 0, cpu: 0, previews: 0 },
    },
    retention: null,
    scan: { policy: protect ? 'enforce' : 'off', set: true },
    signing: null,
    envs: [
      {
        id: `${id}-prod`,
        name: 'prod',
        kind: 'production',
        protected: protect,
        quota: null,
        defaults: null,
      },
    ],
    partial: false,
  }
}

describe('projectSetup', () => {
  it('never lowers a protection and says when a limit is below use', () => {
    const items = planSetupCopy(
      snapshot('from', 3, false),
      snapshot('to', 20, true),
    )
    expect(items.filter((i) => i.kept).map((i) => i.setting)).toEqual([
      'protected',
      'scan_policy',
    ])
    const quota = items.find((i) => i.setting === 'quota')?.changes?.[0]
    expect(quota?.belowUse).toBe(8)
    expect(quota?.raised).toBeUndefined()
  })

  it('reads back an unclear write instead of sending it again', async () => {
    const items = planSetupCopy(
      snapshot('from', 10, false),
      snapshot('to', 5, false),
    )
    const write = vi.fn(() => Promise.reject(new ApiError(502, 'gateway')))
    const seen: SetupStatus[] = []
    await applySetupCopy(
      items,
      { read: () => Promise.resolve(items[0]!.now), write },
      (_key, result) => seen.push(result.status),
    )
    expect(write).toHaveBeenCalledTimes(1)
    expect(seen).toEqual(['unclear'])
  })

  it('names the instance default as a raise and sends one write per scope', () => {
    const from = snapshot('from', 0, false)
    const items = planSetupCopy(from, snapshot('to', 5, false))
    expect(items.map((i) => i.key)).toEqual(['quota:to'])
    expect(items[0]?.changes?.[0]?.raised).toEqual({ from: 5, to: 20 })
  })

  it('keeps the default off an unprotected or unreadable environment', () => {
    const envs = [
      { id: 'a', protected: true },
      { id: 'b', protected: false },
    ]
    expect(refusesDefaultMove('a', 'b', envs)).toBe(true)
    expect(refusesDefaultMove('hidden', 'a', envs)).toBe(true)
    expect(refusesDefaultMove('b', 'a', envs)).toBe(false)
    const to = { ...snapshot('to', 5, false), defaultEnvId: 'hidden' }
    const from = { ...snapshot('from', 5, false), defaultEnvId: 'from-prod' }
    expect(planSetupCopy(from, to)).toEqual([])
  })

  it('does not call an unset policy stricter and warns on lower retention', () => {
    const from = {
      ...snapshot('from', 5, false),
      scan: { policy: '', set: false },
      retention: { keep_runs: 5, keep_days: 0, own: true },
    }
    const to = {
      ...snapshot('to', 5, false),
      retention: { keep_runs: 20, keep_days: 0, own: true },
    }
    const items = planSetupCopy(from, to)
    expect(items.find((i) => i.setting === 'scan_policy')?.unsure).toBe(true)
    expect(items.find((i) => i.setting === 'retention')?.dropsArtifacts).toBe(
      true,
    )
  })

  it('judges an environment quota on its own limits, not on the parents', () => {
    const own = (max: number) => {
      const quota = snapshot('q', max, false).quota!
      quota.effective_limits.max_apps = 4
      return quota
    }
    const withQuota = (id: string, max: number) => {
      const s = snapshot(id, 5, false)
      const [env] = s.envs
      if (!env) throw new Error('snapshot has no environment')
      env.quota = own(max)
      return s
    }
    const items = planSetupCopy(withQuota('from', 0), withQuota('to', 8))
    const change = items.find((i) => i.environment === 'prod')?.changes?.[0]
    expect(change?.raised).toEqual({ from: 8, to: 0 })
  })

  it('does not call an existing hook repaired', async () => {
    const failed = { webhook_registration: { state: 'failed' } }
    const seen: SetupStatus[] = []
    await repairHooks(
      ['web'],
      {
        read: () => Promise.resolve(failed),
        register: () =>
          Promise.resolve({ webhook_registration: { state: 'found' } }),
      },
      (_app, result) => seen.push(result.status),
    )
    expect(seen).toEqual(['hook_exists'])
  })

  it('marks polling and does not call an unrepairable hook fine', async () => {
    const source = {
      webhook_url_warning: 'private_address',
      webhook_registration: { state: 'failed' },
      poll: { enabled: true },
    }
    expect(classifyHook('web', source)?.polled).toBe(true)
    const seen: SetupStatus[] = []
    await repairHooks(
      ['web'],
      {
        read: () => Promise.resolve(source),
        register: () => Promise.reject(new Error('must not be called')),
      },
      (_app, result) => seen.push(result.status),
    )
    expect(seen).toEqual(['changed_since_plan'])
  })
})
