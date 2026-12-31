import { describe, expect, it } from 'vitest'
import { recommendNextAction, type NextActionKind } from './deployNextAction'

describe('recommendNextAction', () => {
  const cases: Array<
    [string, Parameters<typeof recommendNextAction>[0], NextActionKind]
  > = [
    [
      'build step',
      { stageKey: 'build', causeId: 'build_step_failed', hasLastGood: true },
      'logs',
    ],
    ['build no cause', { stageKey: 'build', hasLastGood: true }, 'logs'],
    [
      'refused license',
      { stageKey: 'rollout', hasLastGood: true, licenseBlocked: true },
      'license',
    ],
    [
      'health with good',
      {
        stageKey: 'health-check',
        causeId: 'health_check_failed',
        hasLastGood: true,
      },
      'rollback',
    ],
    [
      'health stage only',
      { stageKey: 'health-check', hasLastGood: true },
      'rollback',
    ],
    [
      'crash rollout with good',
      { stageKey: 'rollout', causeId: 'oom_killed', hasLastGood: true },
      'rollback',
    ],
    [
      'health no good',
      {
        stageKey: 'health-check',
        causeId: 'health_check_failed',
        hasLastGood: false,
      },
      'retry',
    ],
    [
      'registry auth',
      {
        stageKey: 'rollout',
        causeId: 'registry_auth_failed',
        hasLastGood: true,
      },
      'registry',
    ],
    [
      'client registry rule',
      { stageKey: 'build', causeId: 'registry-auth', hasLastGood: false },
      'registry',
    ],
    [
      'image pull',
      { stageKey: 'rollout', causeId: 'image_pull_failed', hasLastGood: true },
      'registry',
    ],
    [
      'unknown',
      { stageKey: 'rollout', causeId: 'something_else', hasLastGood: true },
      'retry',
    ],
    ['unknown cutover', { stageKey: 'cutover', hasLastGood: false }, 'retry'],
    [
      'known cause, nothing to roll back to',
      {
        stageKey: 'rollout',
        causeId: 'health-check-timeout',
        hasLastGood: false,
        hasFix: true,
      },
      'fix',
    ],
    [
      'known cause with good still rolls back',
      {
        stageKey: 'health-check',
        causeId: 'health-check-timeout',
        hasLastGood: true,
        hasFix: true,
      },
      'rollback',
    ],
    [
      'disk full',
      {
        stageKey: 'build',
        causeId: 'disk_full',
        hasLastGood: true,
        canFreeDisk: true,
      },
      'disk',
    ],
    [
      'build out of memory with swap fix',
      {
        stageKey: 'build',
        causeId: 'build_out_of_memory',
        hasLastGood: false,
        swapAvailable: true,
      },
      'swap',
    ],
    [
      'build out of memory without swap fix',
      { stageKey: 'build', causeId: 'build_out_of_memory', hasLastGood: false },
      'logs',
    ],
    [
      'registry rate limit',
      {
        stageKey: 'rollout',
        causeId: 'registry_rate_limited',
        hasLastGood: true,
      },
      'ratelimit',
    ],
  ]
  it.each(cases)('%s', (_n, input, want) => {
    expect(recommendNextAction(input)).toBe(want)
  })
})
