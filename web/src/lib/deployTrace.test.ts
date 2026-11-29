import { describe, expect, it } from 'vitest'
import type {
  DeployStepEvent,
  DeployStepStatus,
} from '../hooks/useDeployStepStream'
import { derivePullStep } from './deployTrace'

function ev(
  step: string,
  status: DeployStepStatus,
  extra: Partial<DeployStepEvent> = {},
): DeployStepEvent {
  return { step, status, timestamp: '2026-01-01T00:00:00Z', ...extra }
}

describe('derivePullStep', () => {
  it('keeps the fallback when no trace rows exist', () => {
    expect(derivePullStep([], 'done')).toEqual({ status: 'done' })
    expect(derivePullStep([ev('building', 'done')], 'failed')).toEqual({
      status: 'failed',
    })
  })

  it('is done only when resolve and pull both succeeded', () => {
    const steps = [ev('resolve_digest', 'done'), ev('image_pull', 'done')]
    expect(derivePullStep(steps, 'done')).toEqual({ status: 'done' })
  })

  it('is done when the pull succeeded and no digest resolve was needed', () => {
    expect(derivePullStep([ev('image_pull', 'done')], 'done').status).toBe(
      'done',
    )
  })

  it('warns with the error text when the digest resolve failed', () => {
    const steps = [
      ev('resolve_digest', 'warning', {
        reason: 'DigestResolveFailed',
        detail: 'registry timeout',
      }),
      ev('image_pull', 'done'),
    ]
    expect(derivePullStep(steps, 'done')).toEqual({
      status: 'warning',
      detail: 'registry timeout',
    })
  })

  it('fails when the image pull failed, even after a digest warning', () => {
    const steps = [
      ev('resolve_digest', 'warning', { detail: 'x' }),
      ev('image_pull', 'failed'),
    ]
    expect(derivePullStep(steps, 'done').status).toBe('failed')
  })

  it('runs while a pull row is running', () => {
    const steps = [ev('resolve_digest', 'done'), ev('image_pull', 'running')]
    expect(derivePullStep(steps, 'running').status).toBe('running')
  })

  it('uses the last event of a repeated step', () => {
    const steps = [ev('image_pull', 'running'), ev('image_pull', 'done')]
    expect(derivePullStep(steps, 'done').status).toBe('done')
  })

  it('falls back when only the resolve succeeded so far', () => {
    expect(derivePullStep([ev('resolve_digest', 'done')], 'running')).toEqual({
      status: 'running',
    })
  })
})
