import { describe, expect, it } from 'vitest'
import type { HubRun, HubStage } from '../queries/hub'
import {
  filterByStatus,
  hubJobActions,
  statusBucket,
  statusCounts,
} from './hubView'

function stage(status: string): HubStage {
  return {
    key: 'build',
    name: 'build',
    status,
    duration_ms: 0,
    cache: { state: 'unknown' },
  }
}

function run(kind: HubRun['kind'], status: string): HubRun {
  return { kind, id: status, app: 'shop', status, duration_ms: 0, stages: [] }
}

describe('hubJobActions', () => {
  it('has no job actions for a deploy row', () => {
    expect(hubJobActions(run('deploy', 'failed'), stage('failed'))).toBeNull()
  })

  it('allows retry of a failed job in a finished pipeline run', () => {
    const a = hubJobActions(run('pipeline', 'failed'), stage('failed'))
    expect(a?.retry).toEqual({ enabled: true })
    expect(a?.cancel).toEqual({ enabled: false, reason: 'runFinished' })
  })

  it('allows cancel of a running job and explains the retry refusal', () => {
    const a = hubJobActions(run('pipeline', 'running'), stage('running'))
    expect(a?.cancel).toEqual({ enabled: true })
    expect(a?.retry).toEqual({ enabled: false, reason: 'running' })
  })

  it('explains a job that already finished inside a running run', () => {
    const a = hubJobActions(run('pipeline', 'running'), stage('succeeded'))
    expect(a?.cancel).toEqual({ enabled: false, reason: 'jobFinished' })
  })

  it('refuses retry of a succeeded job in a finished run', () => {
    const a = hubJobActions(run('pipeline', 'succeeded'), stage('succeeded'))
    expect(a?.retry).toEqual({ enabled: false, reason: 'notRetryable' })
  })
})

describe('status buckets', () => {
  it('folds deploy and pipeline statuses together', () => {
    expect(statusBucket('ready')).toBe('succeeded')
    expect(statusBucket('succeeded')).toBe('succeeded')
    expect(statusBucket('building')).toBe('running')
    expect(statusBucket('rolled_back')).toBe('failed')
    expect(statusBucket('canceled')).toBe('cancelled')
    expect(statusBucket('queued')).toBe('other')
  })

  it('counts and filters runs per bucket', () => {
    const runs = [
      run('deploy', 'ready'),
      run('pipeline', 'succeeded'),
      run('pipeline', 'failed'),
      run('deploy', 'queued'),
    ]
    expect(statusCounts(runs)).toEqual({
      running: 0,
      succeeded: 2,
      failed: 1,
      cancelled: 0,
      other: 1,
    })
    expect(filterByStatus(runs, 'failed')).toHaveLength(1)
    expect(filterByStatus(runs, '')).toHaveLength(4)
    expect(filterByStatus(runs, 'cancelled')).toEqual([])
  })
})
