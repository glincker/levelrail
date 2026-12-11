import { describe, expect, it } from 'vitest'
import { formatCpuNumber, formatCpuPercent, settingNumber } from './cpuAlerts'

describe('cpu readings', () => {
  it('keeps unknown apart from zero', () => {
    expect(formatCpuPercent(undefined)).toBeNull()
    expect(formatCpuPercent(0)).toBe('0%')
    expect(formatCpuPercent(0.0004)).toBe('<0.001%')
    expect(formatCpuPercent(0.0038)).toBe('0.004%')
    expect(formatCpuPercent(0.1834)).toBe('0.183%')
    expect(formatCpuPercent(3.456)).toBe('3.46%')
    expect(formatCpuPercent(42.04)).toBe('42.0%')
    expect(formatCpuNumber(0.0004)).toBe('<0.001')
    expect(settingNumber(undefined, 'alerts.cpu_host_percent')).toBeUndefined()
    expect(settingNumber([], 'alerts.cpu_host_percent')).toBeUndefined()
  })
})
