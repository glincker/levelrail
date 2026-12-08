import { describe, expect, it } from 'vitest'
import type {
  DeployStepEvent,
  DeployStepStatus,
} from '../hooks/useDeployStepStream'
import {
  buildDeployRail,
  defaultRailStage,
  imageSizeFromSteps,
  stageLogLines,
  type DeployRailInput,
} from './deployRail'

const START = '2026-01-01T00:00:00.000Z'

function ev(
  step: string,
  status: DeployStepStatus,
  from: number,
  to: number,
  extra: Partial<DeployStepEvent> = {},
): DeployStepEvent {
  const at = (s: number) => new Date(Date.parse(START) + s * 1000).toISOString()
  return {
    step,
    status,
    timestamp: at(to),
    started_at: at(from),
    ended_at: at(to),
    ...extra,
  }
}

function input(over: Partial<DeployRailInput>): DeployRailInput {
  return {
    steps: [],
    buildStages: [],
    phase: 'live',
    isStatic: false,
    isLatestAttempt: true,
    hasBuildOutput: false,
    startedAt: START,
    finishedAt: START,
    nowMs: Date.parse(START) + 60_000,
    ...over,
  }
}

const good = [
  ev('resolve_digest', 'done', 0, 1),
  ev('image_inspect', 'done', 1, 2, { detail: '20.8 MiB, linux/arm64' }),
  ev('container_start', 'done', 2, 3),
  ev('readiness_gate', 'done', 3, 30),
  ev('cutover', 'done', 30, 38),
  ev('deploy_summary', 'done', 38, 38),
]

describe('buildDeployRail', () => {
  it('times a live deploy from the trace, not the attempt row', () => {
    const rail = buildDeployRail(input({ steps: good }))
    expect(rail.outcome).toBe('live')
    expect(rail.totalMs).toBe(38_000)
    expect(rail.stages.map((s) => s.id)).toEqual([
      'image',
      'container',
      'readiness',
      'cutover',
    ])
    expect(defaultRailStage(rail)).toBe('cutover')
    expect(imageSizeFromSteps(good)).toBe('20.8 MiB')
  })

  it('selects the failed stage and lists what was not reached', () => {
    const rail = buildDeployRail(
      input({
        phase: 'rollout_failed',
        steps: [
          ev('container_start', 'done', 0, 1),
          ev('readiness_gate', 'failed', 1, 9),
        ],
      }),
    )
    expect(rail.outcome).toBe('failed')
    expect(rail.failedStage).toBe('readiness')
    expect(defaultRailStage(rail)).toBe('readiness')
    expect(rail.stages.find((s) => s.id === 'cutover')?.status).toBe('pending')
  })

  it('does not fail a stage over a retried probe', () => {
    const rail = buildDeployRail(
      input({
        steps: [
          ev('readiness_probe', 'failed', 0, 1, { key: 'readiness_probe.1' }),
          ev('readiness_gate', 'done', 1, 2),
        ],
      }),
    )
    expect(rail.stages[0]?.status).toBe('done')
  })

  it('selects the running stage while deploying', () => {
    const rail = buildDeployRail(
      input({
        phase: 'rolling_out',
        steps: [
          ev('image_pull', 'done', 0, 1),
          ev('container_create', 'running', 1, 1),
        ],
      }),
    )
    expect(rail.outcome).toBe('deploying')
    expect(defaultRailStage(rail)).toBe('container')
  })

  it('stops the spinner of a canceled deploy', () => {
    const rail = buildDeployRail(
      input({
        phase: 'canceled',
        steps: [ev('image_pull', 'running', 0, 0)],
      }),
    )
    expect(rail.outcome).toBe('canceled')
    expect(rail.stages[0]?.status).toBe('canceled')
  })

  it('is empty for a deploy that recorded nothing', () => {
    const rail = buildDeployRail(input({ phase: 'queued' }))
    expect(rail.stages).toEqual([])
    expect(rail.totalMs).toBeNull()
    expect(defaultRailStage(rail)).toBeNull()
  })

  it('gives each stage its own trace lines and the build the rest', () => {
    const rail = buildDeployRail(input({ steps: good, hasBuildOutput: true }))
    const lines = [
      '[trace] image_pull (web): done',
      '#5 npm ci',
      '[trace] cutover (web): done',
    ].map((line, id) => ({ id, line, stream: 'stdout' as const }))
    expect(stageLogLines(lines, 'image', rail).map((l) => l.id)).toEqual([0])
    expect(stageLogLines(lines, 'build', rail).map((l) => l.id)).toEqual([1])
    expect(stageLogLines(lines, 'cutover', rail).map((l) => l.id)).toEqual([2])
  })
})

describe('buildDeployRail post-deploy failure', () => {
  it('blames readiness, not the build, when the release dies after cutover', () => {
    const rail = buildDeployRail(
      input({ phase: 'failed', postDeploy: true, hasBuildOutput: true }),
    )
    expect(rail.failedStage).toBe('readiness')
  })
})
