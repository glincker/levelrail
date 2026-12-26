import { z } from 'zod'
import { fromCron, refineCronFields, toCron } from './cronSchedule'
import type {
  ScheduledTask,
  ScheduledTaskRequest,
} from '../types/scheduledTasks'

const optionalCount = z.string().trim().regex(/^\d*$/, 'whole number')

export const jobSchema = z
  .object({
    name: z
      .string()
      .trim()
      .regex(/^([a-z0-9][a-z0-9_-]{0,62})?$/, 'invalid'),
    command: z.string().trim(),
    mode: z.enum(['fresh', 'exec', 'http']),
    httpMethod: z.enum(['GET', 'POST', 'PUT', 'PATCH', 'DELETE']),
    httpPath: z.string().trim(),
    httpBody: z.string(),
    httpBackground: z.boolean(),
    httpHeaders: z.array(
      z.object({
        name: z.string().trim(),
        secretRef: z.string().trim(),
        value: z.string().trim(),
        prefix: z.string(),
      }),
    ),
    timezone: z.string().trim().min(1, 'required'),
    frequency: z.enum(['daily', 'weekly', 'custom']),
    time: z.string().trim(),
    weekday: z.string().trim(),
    customCron: z.string().trim(),
    enabled: z.boolean(),
    concurrencyPolicy: z.enum([
      'allow',
      'forbid',
      'replace',
      'queue',
      'queue-one',
    ]),
    timeoutSeconds: optionalCount,
    maxRetries: optionalCount,
    retryBackoffSeconds: optionalCount,
    catchUp: z.enum(['skip', 'run_once']),
    catchUpLookbackSeconds: optionalCount,
    memoryLimitMb: optionalCount,
    cpuLimitMillis: optionalCount,
    warnAfterSeconds: optionalCount,
    afterJob: z.string(),
  })
  .superRefine((data, ctx) => {
    refineCronFields(data, ctx)
    if (data.mode === 'http') {
      if (!data.httpPath.startsWith('/') || data.httpPath.startsWith('//')) {
        ctx.addIssue({ code: 'custom', message: 'path', path: ['httpPath'] })
      }
    } else if (data.command === '') {
      ctx.addIssue({ code: 'custom', message: 'required', path: ['command'] })
    }
  })

export type JobFormValues = z.infer<typeof jobSchema>

export const DEFAULT_JOB_VALUES: JobFormValues = {
  name: '',
  command: '',
  mode: 'fresh',
  httpMethod: 'POST',
  httpPath: '',
  httpBody: '',
  httpBackground: false,
  httpHeaders: [],
  timezone: 'UTC',
  enabled: true,
  concurrencyPolicy: 'forbid',
  timeoutSeconds: '',
  maxRetries: '',
  retryBackoffSeconds: '',
  catchUp: 'skip',
  catchUpLookbackSeconds: '',
  memoryLimitMb: '',
  cpuLimitMillis: '',
  warnAfterSeconds: '',
  afterJob: '',
  ...fromCron('0 3 * * *'),
}

// The script of a ["sh", "-c", script] argv (or /bin/sh), else null.
export function shellScript(command: string[]): string | null {
  const [shell, flag, script] = command
  const isShell = shell === 'sh' || shell === '/bin/sh'
  return command.length === 3 && isShell && flag === '-c'
    ? (script ?? '')
    : null
}

// Any other argv shows space-joined, an honest if lossy display.
export function commandToDisplay(command: string[]): string {
  return shellScript(command) ?? command.join(' ')
}

// Untouched text keeps the stored argv, so quoting and shell-less images survive.
function displayToCommand(value: string, stored?: string[]): string[] {
  if (stored && value.trim() === commandToDisplay(stored).trim()) return stored
  return value === '' ? [] : ['sh', '-c', value.trim()]
}

function numStr(v: number | undefined): string {
  return v ? String(v) : ''
}

function numOrUndefined(v: string): number | undefined {
  return v === '' ? undefined : Number(v)
}

// An edit keeps omitted fields, so emptying a saved number must send 0.
function numOrClear(v: string, saved: number | undefined): number | undefined {
  return numOrUndefined(v) ?? (saved ? 0 : undefined)
}

export function toFormValues(task: ScheduledTask): JobFormValues {
  return {
    name: task.name ?? '',
    command: commandToDisplay(task.command),
    mode: task.mode ?? 'exec',
    httpMethod: task.http?.method ?? 'POST',
    httpPath: task.http?.path ?? '',
    httpBody: task.http?.body ?? '',
    httpBackground: task.http?.background ?? false,
    httpHeaders: (task.http?.headers ?? []).map((h) => ({
      name: h.name,
      secretRef: h.secretRef ?? '',
      value: h.value ?? '',
      prefix: h.prefix ?? '',
    })),
    timezone: task.timezone || 'UTC',
    enabled: task.enabled,
    concurrencyPolicy:
      task.concurrency_policy === 'skip' ? 'forbid' : task.concurrency_policy,
    timeoutSeconds: numStr(task.timeout_seconds),
    maxRetries: numStr(task.max_retries),
    retryBackoffSeconds: numStr(task.retry_backoff_seconds),
    catchUp: task.catch_up ?? 'skip',
    catchUpLookbackSeconds: numStr(task.catch_up_lookback_seconds),
    memoryLimitMb: numStr(task.memory_limit_mb),
    cpuLimitMillis: numStr(task.cpu_limit_millis),
    warnAfterSeconds: numStr(task.warn_after_seconds),
    afterJob: task.after_job ?? '',
    // A chained job stores a placeholder schedule, so unchaining starts from the default.
    ...fromCron(task.after_job ? '0 3 * * *' : task.schedule),
  }
}

export function toRequest(
  values: JobFormValues,
  task?: ScheduledTask,
): ScheduledTaskRequest {
  return {
    name: values.name || (task?.name ? '' : undefined),
    mode: values.mode,
    command:
      values.mode === 'http'
        ? []
        : displayToCommand(values.command, task?.command),
    http:
      values.mode === 'http'
        ? {
            method: values.httpMethod,
            path: values.httpPath,
            body: values.httpBody || (task ? '' : undefined),
            background: values.httpBackground,
            headers: values.httpHeaders
              .filter((h) => h.name !== '')
              // All keys go out: the server decodes rows over the stored ones.
              .map((h) => ({
                name: h.name,
                secretRef: h.secretRef,
                value: h.secretRef ? '' : h.value,
                prefix: h.secretRef ? h.prefix : '',
              })),
          }
        : undefined,
    schedule: values.afterJob ? '' : toCron(values),
    after_job: values.afterJob || undefined,
    timezone: values.timezone,
    enabled: values.enabled,
    concurrency_policy: values.concurrencyPolicy,
    timeout_seconds: numOrUndefined(values.timeoutSeconds),
    max_retries: numOrClear(values.maxRetries, task?.max_retries),
    retry_backoff_seconds: numOrClear(
      values.retryBackoffSeconds,
      task?.retry_backoff_seconds,
    ),
    catch_up: values.catchUp,
    catch_up_lookback_seconds: numOrClear(
      values.catchUpLookbackSeconds,
      task?.catch_up_lookback_seconds,
    ),
    memory_limit_mb: numOrClear(values.memoryLimitMb, task?.memory_limit_mb),
    cpu_limit_millis: numOrClear(values.cpuLimitMillis, task?.cpu_limit_millis),
    warn_after_seconds: numOrClear(
      values.warnAfterSeconds,
      task?.warn_after_seconds,
    ),
  }
}
