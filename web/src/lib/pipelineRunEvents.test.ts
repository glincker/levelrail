import { describe, expect, it } from 'vitest'
import {
  EMPTY_LIVE,
  jobMeta,
  parsePipelineEvent,
  reduceLive,
  withLiveStatus,
} from './pipelineRunEvents'
import type { PipelineRun } from '../types/pipelines'

describe('parsePipelineEvent', () => {
  it('parses status, stage, cache and end', () => {
    expect(
      parsePipelineEvent('status', '{"scope":"run","status":"running"}'),
    ).toEqual({ type: 'run', status: 'running', reason: undefined })
    expect(
      parsePipelineEvent(
        'status',
        '{"scope":"job","job":"build","status":"failed","reason":"exit 1"}',
      ),
    ).toEqual({ type: 'job', job: 'build', status: 'failed', reason: 'exit 1' })
    expect(
      parsePipelineEvent(
        'stage',
        '{"job":"build","status":"running","stage":"ci","node":"n1","node_why":"pinned"}',
      ),
    ).toMatchObject({ type: 'stage', node: 'n1', nodeWhy: 'pinned' })
    expect(
      parsePipelineEvent(
        'cache',
        '{"job":"build","cache":{"state":"miss","miss_cause":"lockfile changed"}}',
      ),
    ).toMatchObject({
      type: 'cache',
      cache: { miss_cause: 'lockfile changed' },
    })
    expect(parsePipelineEvent('end', '{"status":"succeeded"}')).toEqual({
      type: 'end',
      status: 'succeeded',
    })
  })
  it('drops malformed or unknown events', () => {
    expect(parsePipelineEvent('status', 'nope')).toBeNull()
    expect(
      parsePipelineEvent('status', '{"scope":"run","status":"zzz"}'),
    ).toBeNull()
    expect(
      parsePipelineEvent('cache', '{"job":"a","cache":{"state":"x"}}'),
    ).toBeNull()
    expect(parsePipelineEvent('future', '{"a":1}')).toBeNull()
  })
})

describe('reduceLive', () => {
  it('keeps earlier stage data when a later status arrives', () => {
    let s = reduceLive(EMPTY_LIVE, {
      type: 'stage',
      job: 'a',
      status: 'running',
      node: 'n1',
      nodeWhy: 'least loaded',
    })
    s = reduceLive(s, { type: 'job', job: 'a', status: 'failed', reason: 'x' })
    expect(s.jobs.a).toMatchObject({
      status: 'failed',
      reason: 'x',
      node: 'n1',
      nodeWhy: 'least loaded',
    })
  })
  it('does not mutate the previous state', () => {
    const next = reduceLive(EMPTY_LIVE, { type: 'run', status: 'running' })
    expect(EMPTY_LIVE.runStatus).toBeUndefined()
    expect(next.runStatus).toBe('running')
  })
})

describe('overlay', () => {
  const run: PipelineRun = {
    id: 'r',
    pipeline_id: 'p',
    pipeline_name: 'ci',
    app: 'a',
    number: 1,
    trigger: 'push',
    status: 'running',
    created_at: '',
    jobs: [
      {
        key: 'a',
        name: 'a',
        needs: [],
        status: 'running',
        attempt: 0,
        steps: [],
      },
    ],
    view: {
      stages: [
        {
          key: 'a',
          name: 'a',
          status: 'running',
          stage: 'ci',
          cache: { state: 'unknown' },
          node: { id: 'n0', why: 'only node' },
        },
      ],
    },
  }
  it('applies live status over the polled run', () => {
    let s = reduceLive(EMPTY_LIVE, {
      type: 'job',
      job: 'a',
      status: 'succeeded',
    })
    s = reduceLive(s, { type: 'end', status: 'succeeded' })
    const out = withLiveStatus(run, s)
    expect(out.status).toBe('succeeded')
    expect(out.jobs?.[0]?.status).toBe('succeeded')
  })
  it('prefers streamed meta over the view', () => {
    const s = reduceLive(EMPTY_LIVE, {
      type: 'cache',
      job: 'a',
      cache: { state: 'hit' },
    })
    expect(jobMeta(run.view?.stages, s, 'a')).toMatchObject({
      stage: 'ci',
      node: 'n0',
      cache: { state: 'hit' },
    })
  })
})
