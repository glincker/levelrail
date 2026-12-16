import { describe, expect, it } from 'vitest'
import { recommendDeployAction } from './deployRecommendedAction'

describe('recommendDeployAction', () => {
  it.each([
    ['health_check_failed', true, 'rollback'],
    ['container_crashed', true, 'rollback'],
    ['container_crashed', false, 'logs'],
    ['compile_error', true, 'buildLog'],
    ['build_timeout', false, 'buildLog'],
    ['image_pull_failed', true, 'retry'],
    ['registry_rate_limited', false, 'retry'],
    ['missing_env', true, 'logs'],
    ['unknown', false, 'logs'],
  ])('%s with last good %s recommends %s', (code, hasLastGood, want) => {
    expect(recommendDeployAction({ code, hasLastGood })).toBe(want)
  })

  it('falls back to the build log when only the failing step says build', () => {
    expect(
      recommendDeployAction({ failingStep: 'build', hasLastGood: true }),
    ).toBe('buildLog')
  })
})
