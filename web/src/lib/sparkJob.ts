import { z } from 'zod'
import { fromCron, refineCronFields, toCron } from './cronSchedule'
import type { RuntimeSetting } from '../types/runtimeSettings'
import type {
  ScheduledTask,
  ScheduledTaskRequest,
} from '../types/scheduledTasks'

// The spark-submit line the control plane builds; used to spot Spark jobs in
// the list because the spark block itself is write-only.
const SPARK_SUBMIT_MARKER = 'spark-submit'
const MASTER_PATTERN = /^local(\[([0-9]+|\*)\])?$/

export interface SparkSettings {
  memoryMb: number
  driverPercent: number
  timeoutSeconds: number
  logRetentionDays: number
}

export function isSparkTask(task: ScheduledTask): boolean {
  return task.command.some((part) => part.includes(SPARK_SUBMIT_MARKER))
}

export const SPARK_SETTING_KEYS = [
  'jobs.spark_memory_limit_mb',
  'jobs.spark_driver_memory_percent',
  'jobs.spark_timeout_seconds',
  'jobs.spark_log_retention_days',
] as const

// Reads the four jobs.spark_* runtime settings; null while any is missing.
export function sparkSettingsFrom(
  settings: RuntimeSetting[] | undefined,
): SparkSettings | null {
  const num = (key: string): number | null => {
    const v = settings?.find((s) => s.key === key)?.value
    const n = typeof v === 'number' ? v : Number(v)
    return v === undefined || Number.isNaN(n) ? null : n
  }
  const memoryMb = num('jobs.spark_memory_limit_mb')
  const driverPercent = num('jobs.spark_driver_memory_percent')
  const timeoutSeconds = num('jobs.spark_timeout_seconds')
  const logRetentionDays = num('jobs.spark_log_retention_days')
  if (
    memoryMb === null ||
    driverPercent === null ||
    timeoutSeconds === null ||
    logRetentionDays === null
  ) {
    return null
  }
  return { memoryMb, driverPercent, timeoutSeconds, logRetentionDays }
}

export function driverHeapMb(memoryMb: number, driverPercent: number): number {
  return Math.floor((memoryMb * driverPercent) / 100)
}

const wholeNumber = z.string().trim().regex(/^\d*$/, 'whole number')

export const sparkJobSchema = z
  .object({
    name: z
      .string()
      .trim()
      .regex(/^[a-z0-9][a-z0-9_-]{0,62}$/, 'invalid'),
    application: z.string().trim().min(1, 'required'),
    args: z.string(),
    master: z.string().trim(),
    resources: z.enum(['defaults', 'custom']),
    memoryMb: wholeNumber,
    timeoutSeconds: wholeNumber,
    timezone: z.string().trim().min(1, 'required'),
    frequency: z.enum(['daily', 'weekly', 'custom']),
    time: z.string().trim(),
    weekday: z.string().trim(),
    customCron: z.string().trim(),
    enabled: z.boolean(),
  })
  .superRefine((data, ctx) => {
    refineCronFields(data, ctx)
    if (data.application.startsWith('-')) {
      ctx.addIssue({
        code: 'custom',
        message: 'path',
        path: ['application'],
      })
    }
    if (data.master !== '' && !MASTER_PATTERN.test(data.master)) {
      ctx.addIssue({ code: 'custom', message: 'master', path: ['master'] })
    }
  })

export type SparkJobFormValues = z.infer<typeof sparkJobSchema>

export function defaultSparkValues(
  task?: ScheduledTask,
  s?: SparkSettings | null,
): SparkJobFormValues {
  const custom = task !== undefined && (task.memory_limit_mb ?? 0) > 0
  return {
    name: task?.name ?? '',
    application: '',
    args: '',
    master: '',
    resources: custom ? 'custom' : 'defaults',
    memoryMb: String(task?.memory_limit_mb || s?.memoryMb || ''),
    timeoutSeconds: String(task?.timeout_seconds || s?.timeoutSeconds || ''),
    timezone: task?.timezone || 'UTC',
    enabled: task?.enabled ?? true,
    ...fromCron(task?.schedule ?? '0 3 * * *'),
  }
}

// One argument per line so spaces inside an argument survive.
export function parseArgs(raw: string): string[] {
  return raw
    .split('\n')
    .map((a) => a.trim())
    .filter((a) => a !== '')
}

// Defaults leave memory and timeout out so the live settings keep applying.
export function toSparkRequest(v: SparkJobFormValues): ScheduledTaskRequest & {
  spark: { application: string; args?: string[]; master?: string }
} {
  const custom = v.resources === 'custom'
  const args = parseArgs(v.args)
  return {
    name: v.name,
    mode: 'fresh',
    command: [],
    schedule: toCron(v),
    timezone: v.timezone,
    enabled: v.enabled,
    memory_limit_mb:
      custom && v.memoryMb !== '' ? Number(v.memoryMb) : undefined,
    timeout_seconds:
      custom && v.timeoutSeconds !== '' ? Number(v.timeoutSeconds) : undefined,
    spark: {
      application: v.application,
      args: args.length > 0 ? args : undefined,
      master: v.master === '' ? undefined : v.master,
    },
  }
}
