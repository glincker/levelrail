import { describe, expect, it } from 'vitest'
import { isHeldByRunningWork } from './runningWork'
import type { UpdatePreflight } from './updates'

describe('isHeldByRunningWork', () => {
  const pre = (code: string, status: string) =>
    ({ checks: [{ code, status }] }) as UpdatePreflight

  it('is set only by a failing running work check', () => {
    expect(isHeldByRunningWork(pre('running_work', 'fail'))).toBe(true)
    expect(isHeldByRunningWork(pre('disk_space', 'fail'))).toBe(false)
    expect(isHeldByRunningWork(undefined)).toBe(false)
  })
})
