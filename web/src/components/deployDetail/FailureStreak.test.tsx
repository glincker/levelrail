import { describe, expect, it } from 'vitest'
import { failureStreak } from '../../lib/failureStreak'
import type {
  DeployAttempt,
  DeployAttemptStatus,
} from '../../types/deployAttempt'

function attempt(id: string, status: DeployAttemptStatus): DeployAttempt {
  return {
    id,
    service_name: 'web',
    image: `web:${id}`,
    status,
    started_at: '2026-01-01T00:00:00Z',
  }
}

describe('failureStreak', () => {
  const newest = attempt('d4', 'failed')
  const list = [
    newest,
    attempt('d3', 'canceled'),
    attempt('d2', 'failed'),
    attempt('d1', 'succeeded'),
    attempt('d0', 'failed'),
  ]

  it('counts failures back to the last success', () => {
    const streak = failureStreak(list, newest)
    expect(streak?.count).toBe(2)
    expect(streak?.first.id).toBe('d2')
    expect(streak?.lastGood?.id).toBe('d1')
    expect(streak?.sameCause).toBe(false)
  })

  it('is silent for a single failure or a success', () => {
    expect(failureStreak(list, list[4] as DeployAttempt)).toBeNull()
    expect(failureStreak(list, list[3] as DeployAttempt)).toBeNull()
  })
})
