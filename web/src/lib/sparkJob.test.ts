import { describe, expect, it } from 'vitest'
import {
  defaultSparkValues,
  driverHeapMb,
  isSparkTask,
  parseArgs,
  sparkJobSchema,
  sparkSettingsFrom,
  toSparkRequest,
} from './sparkJob'
import type { RuntimeSetting } from '../types/runtimeSettings'
import type { ScheduledTask } from '../types/scheduledTasks'

const setting = (key: string, value: number) =>
  ({ key, value }) as unknown as RuntimeSetting

describe('sparkJob', () => {
  it('reads the four spark settings and returns null when one is missing', () => {
    const all = [
      setting('jobs.spark_memory_limit_mb', 1024),
      setting('jobs.spark_driver_memory_percent', 60),
      setting('jobs.spark_timeout_seconds', 3600),
      setting('jobs.spark_log_retention_days', 14),
    ]
    expect(sparkSettingsFrom(all)).toEqual({
      memoryMb: 1024,
      driverPercent: 60,
      timeoutSeconds: 3600,
      logRetentionDays: 14,
    })
    expect(sparkSettingsFrom(all.slice(1))).toBeNull()
    expect(driverHeapMb(1024, 60)).toBe(614)
  })

  it('spots spark jobs by the submit line', () => {
    const t = {
      command: ['/bin/sh', '-c', 's', 'x', '/opt/spark/bin/spark-submit'],
    }
    expect(isSparkTask(t as ScheduledTask)).toBe(true)
    expect(isSparkTask({ command: ['ls'] } as ScheduledTask)).toBe(false)
  })

  it('builds a request that leaves resources to the defaults', () => {
    const base = defaultSparkValues()
    const v = {
      ...base,
      name: 'wc',
      application: '/opt/job.py',
      args: 'a\n\n b ',
    }
    expect(parseArgs(v.args)).toEqual(['a', 'b'])
    const req = toSparkRequest(v)
    expect(req.memory_limit_mb).toBeUndefined()
    expect(req.spark).toEqual({
      application: '/opt/job.py',
      args: ['a', 'b'],
      master: undefined,
    })
    const custom = toSparkRequest({
      ...v,
      resources: 'custom',
      memoryMb: '512',
    })
    expect(custom.memory_limit_mb).toBe(512)
  })

  it('rejects a bad master and a dash application', () => {
    const base = { ...defaultSparkValues(), name: 'wc' }
    expect(
      sparkJobSchema.safeParse({
        ...base,
        application: '/a.py',
        master: 'yarn',
      }).success,
    ).toBe(false)
    expect(
      sparkJobSchema.safeParse({ ...base, application: '-x', master: '' })
        .success,
    ).toBe(false)
    expect(
      sparkJobSchema.safeParse({
        ...base,
        application: '/a.py',
        master: 'local[4]',
      }).success,
    ).toBe(true)
  })
})
