import { describe, expect, it } from 'vitest'
import { formatCpuPercent, settingNumber } from './cpuAlerts'

describe('cpu readings', () => {
  it('keeps unknown apart from zero', () => {
    expect(formatCpuPercent(undefined)).toBeNull()
    expect(formatCpuPercent(0)).toBe('0.0%')
    expect(settingNumber(undefined, 'alerts.cpu_host_percent')).toBeUndefined()
    expect(settingNumber([], 'alerts.cpu_host_percent')).toBeUndefined()
  })
})
