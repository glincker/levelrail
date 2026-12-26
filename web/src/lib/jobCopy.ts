import { toFormValues, toRequest, type JobFormValues } from './jobForm'
import type {
  ScheduledTask,
  ScheduledTaskRequest,
} from '../types/scheduledTasks'

const NAME_MAX = 63

// First free "<name>-copy" within the server's length limit; unnamed stays unnamed.
export function copyName(name: string | undefined, taken: string[]): string {
  if (!name) return ''
  const used = new Set(taken)
  for (let n = 1; ; n++) {
    const suffix = n === 1 ? '-copy' : `-copy-${n}`
    const candidate = name.slice(0, NAME_MAX - suffix.length) + suffix
    if (!used.has(candidate)) return candidate
  }
}

// A copy starts off so it cannot double-run the original by surprise.
export function toCopyValues(
  source: ScheduledTask,
  jobs: ScheduledTask[],
): JobFormValues {
  return {
    ...toFormValues(source),
    name: copyName(
      source.name,
      jobs.map((j) => j.name ?? ''),
    ),
    enabled: false,
  }
}

// Carries the settings the form does not edit, and the stored argv.
export function toCopyRequest(
  values: JobFormValues,
  source: ScheduledTask,
): ScheduledTaskRequest {
  return {
    ...toRequest(values, source),
    alert_on_failure: source.alert_on_failure,
    keep_runs: source.keep_runs || undefined,
    keep_days: source.keep_days || undefined,
  }
}

// ref: dbcd4faccb69
