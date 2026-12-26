import { describe, expect, it } from 'vitest'
import { toFormValues, toRequest } from './jobForm'
import type { ScheduledTask } from '../types/scheduledTasks'

const stored: ScheduledTask = {
  id: 'task_1',
  service_name: 'demo-app',
  command: ['sh', '-c', 'echo hi'],
  schedule: '0 3 * * *',
  enabled: true,
  concurrency_policy: 'forbid',
  catch_up: 'run_once',
  catch_up_lookback_seconds: 3600,
  warn_after_seconds: 60,
  consecutive_failures: 0,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

describe('toRequest clearing', () => {
  it('round trips saved warn and catch-up values', () => {
    const req = toRequest(toFormValues(stored), stored)
    expect(req.warn_after_seconds).toBe(60)
    expect(req.catch_up).toBe('run_once')
    expect(req.catch_up_lookback_seconds).toBe(3600)
  })

  it('sends 0 when a saved value is emptied', () => {
    const values = {
      ...toFormValues(stored),
      warnAfterSeconds: '',
      catchUpLookbackSeconds: '',
    }
    const req = toRequest(values, stored)
    expect(req.warn_after_seconds).toBe(0)
    expect(req.catch_up_lookback_seconds).toBe(0)
  })
})
