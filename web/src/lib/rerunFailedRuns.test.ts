import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './apiError'
import {
  planRerun,
  runRerun,
  type RerunRequests,
  type RerunResult,
} from './rerunFailedRuns'
import type { PipelineRunRow } from '../types/pipelineOverview'
import type { PipelineRerunEffects, PipelineRun } from '../types/pipelines'

const NOW = Date.parse('2026-12-24T12:00:00Z')

function row(id: string, hour: number, extra: Partial<PipelineRunRow> = {}) {
  return {
    id,
    app: 'api',
    pipeline: 'ci',
    number: hour,
    status: 'failed',
    trigger: 'push',
    ref: 'main',
    created_at: `2026-12-24T${String(hour).padStart(2, '0')}:00:00Z`,
    approval_pending: false,
    hold_pending: false,
    can_decide: false,
    ...extra,
  } as PipelineRunRow
}

const HARMLESS: PipelineRerunEffects = { known: true }
const DEPLOYS: PipelineRerunEffects = { known: true, targets: ['api'] }

function run(rerun?: PipelineRerunEffects) {
  return {
    status: 'failed',
    jobs: [{ attempt: 1, steps: [{ kind: 'run' }] }],
    rerun,
  } as unknown as PipelineRun
}

function fake(rows: PipelineRunRow[], rerun = HARMLESS) {
  return {
    listRuns: vi.fn<RerunRequests['listRuns']>((q) =>
      Promise.resolve({
        runs: q.status ? rows.filter((r) => r.status === q.status) : rows,
      }),
    ),
    getRun: vi.fn<RerunRequests['getRun']>(() => Promise.resolve(run(rerun))),
    getApp: vi.fn<RerunRequests['getApp']>(() =>
      Promise.resolve({ environment_id: 'e1' }),
    ),
    listEnvironments: vi.fn<RerunRequests['listEnvironments']>(() =>
      Promise.resolve([{ id: 'e1', name: 'prod', protected: true } as never]),
    ),
    rerun: vi.fn<RerunRequests['rerun']>(() => Promise.resolve({})),
  }
}

async function send(
  requests: ReturnType<typeof fake>,
  unclear = new Set<string>(),
) {
  const plan = await planRerun(requests, unclear, NOW)
  const results: RerunResult[] = []
  const stopped = await runRerun(
    plan.candidates.filter((c) => !c.leftOut),
    requests,
    unclear,
    () => true,
    (r) => results.push(r),
  )
  return { results, stopped }
}

describe('planRerun', () => {
  it('leaves out superseded and held runs', async () => {
    const requests = fake([
      row('newOk', 10, { status: 'succeeded' }),
      row('old', 9),
      row('held', 8, { ref: 'x', hold_pending: true }),
      row('other', 7, { ref: 'dev' }),
      row('older', 6, { ref: 'dev' }),
    ])
    const plan = await planRerun(requests, new Set(), NOW)
    expect(plan.candidates.map((c) => [c.row.id, c.leftOut])).toEqual([
      ['old', 'newer'],
      ['other', undefined],
      ['older', 'newer'],
    ])
  })

  it('leaves out a deploy run when the pipeline ran later on any ref', async () => {
    const requests = fake(
      [row('next', 10, { ref: 'v2', status: 'running' }), row('v1', 9)],
      DEPLOYS,
    )
    const plan = await planRerun(requests, new Set(), NOW)
    expect(plan.candidates[0]?.leftOut).toBe('newer')
  })

  it('names the environment of a deploy target', async () => {
    const plan = await planRerun(fake([row('a', 9)], DEPLOYS), new Set(), NOW)
    expect(plan.candidates[0]).toMatchObject({
      deploy: 'yes',
      preselected: false,
      targets: [{ name: 'api', environment: 'prod', protected: true }],
    })
  })

  it.each<[string, PipelineRerunEffects | undefined]>([
    ['a deploy', DEPLOYS],
    ['a deploy to a hidden app', { known: true, hidden_targets: 1 }],
    ['a pipeline it starts', { known: true, starts: ['ship'] }],
    ['a newer deployment', { ...DEPLOYS, newer_deployment: true }],
    ['effects not fully read', { known: false }],
    ['an older server', undefined],
  ])('does not tick a run with %s', async (_, rerun) => {
    const requests = fake([row('a', 9)])
    requests.getApp.mockResolvedValue({})
    requests.getRun.mockResolvedValue(run(rerun))
    const plan = await planRerun(requests, new Set(), NOW)
    expect(plan.candidates[0]?.leftOut).toBeUndefined()
    expect(plan.candidates[0]?.preselected).toBe(false)
  })

  it('ticks a run the server calls harmless', async () => {
    const plan = await planRerun(fake([row('a', 9)]), new Set(), NOW)
    expect(plan.candidates[0]).toMatchObject({
      deploy: 'no',
      preselected: true,
    })
  })

  it('follows the cursor and stops on 429', async () => {
    const requests = fake([])
    requests.listRuns
      .mockResolvedValueOnce({ runs: [row('a', 9)], next_cursor: 'n' })
      .mockResolvedValueOnce({ runs: [row('b', 8, { ref: 'dev' })] })
    const plan = await planRerun(requests, new Set(), NOW)
    expect(plan.candidates).toHaveLength(2)

    const limited = fake([row('a', 9)])
    limited.getRun.mockRejectedValue(new ApiError(429, 'slow down'))
    await expect(planRerun(limited, new Set(), NOW)).rejects.toMatchObject({
      stop: 'limited',
    })
  })
})

describe('runRerun', () => {
  const two = () => [row('a', 9), row('b', 8, { ref: 'dev' })]

  it('stops on a 403', async () => {
    const requests = fake(two())
    requests.rerun.mockRejectedValue(new ApiError(403, 'no'))
    const { results, stopped } = await send(requests)
    expect(stopped).toBe('forbidden')
    expect(results.map((r) => r.state)).toEqual(['refused', 'notSent'])
    expect(requests.rerun).toHaveBeenCalledTimes(1)
  })

  it('reads again after an unclear answer and never resends', async () => {
    const requests = fake([row('a', 9)])
    requests.rerun.mockRejectedValue(new TypeError('network'))
    const unclear = new Set<string>()
    const { results } = await send(requests, unclear)
    expect(results[0]?.state).toBe('unclear')
    await send(requests, unclear)
    expect(requests.rerun).toHaveBeenCalledTimes(1)
  })

  it('checks again for a newer run before sending', async () => {
    const requests = fake([row('a', 9)])
    const plan = await planRerun(requests, new Set(), NOW)
    requests.listRuns.mockResolvedValue({
      runs: [row('z', 11, { status: 'succeeded' }), row('a', 9)],
    })
    const results: RerunResult[] = []
    await runRerun(
      plan.candidates,
      requests,
      new Set(),
      () => true,
      (r) => results.push(r),
    )
    expect(results[0]?.state).toBe('newer')
    expect(requests.rerun).not.toHaveBeenCalled()
  })

  it.each<[string, PipelineRerunEffects, string]>([
    ['deployed', { ...DEPLOYS, newer_deployment: true }, 'deployed'],
    ['chained', { ...DEPLOYS, starts: ['ship'] }, 'changed'],
  ])('does not send a run %s since it was listed', async (_, now, state) => {
    const requests = fake([row('a', 9)], DEPLOYS)
    const plan = await planRerun(requests, new Set(), NOW)
    requests.getRun.mockResolvedValue(run(now))
    const results: RerunResult[] = []
    await runRerun(
      plan.candidates,
      requests,
      new Set(),
      () => true,
      (r) => results.push(r),
    )
    expect(results[0]?.state).toBe(state)
    expect(requests.rerun).not.toHaveBeenCalled()
  })

  it('sends nothing after the dialog closed', async () => {
    const requests = fake(two())
    const plan = await planRerun(requests, new Set(), NOW)
    let open = true
    requests.rerun.mockImplementation(() => {
      open = false
      return Promise.resolve({})
    })
    const results: RerunResult[] = []
    await runRerun(
      plan.candidates,
      requests,
      new Set(),
      () => open,
      (r) => results.push(r),
    )
    expect(results.map((r) => r.state)).toEqual(['started', 'notSent'])
  })
})
