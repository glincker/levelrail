import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { envNumber } from '../lib/shellLive'
import { getOneShotJob, type OneShotJob } from './oneShotJob'
import { useApiMutation } from './useApiMutation'

const DEFAULT_POLL_MS = 1000
const RESULT_PREFIX = 'LR_QUEUE_RETRY '

export interface QueueRetryTarget {
  app: string
  database: string
  queue: string
  prefix: string
  // Absent retries every failed job, up to the server cap.
  jobId?: string
}

export interface QueueRetryAnswer {
  preview: boolean
  run_id?: string
  cap: number
  all: boolean
  connection_env: string[]
  command: string[]
}

export interface QueueRetryResult {
  result: string
  retried: number | null
  errors: number | null
  remaining: number | null
}

export function useQueueRetry(target: QueueRetryTarget) {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [],
    fn: (preview: boolean) =>
      apiRequest<QueueRetryAnswer>(
        `/api/v1/apps/${encodeURIComponent(target.app)}/queues/${encodeURIComponent(target.database)}/${encodeURIComponent(target.queue)}/retry`,
        {
          method: 'POST',
          body: {
            ...(target.jobId ? { job_id: target.jobId } : { all: true }),
            prefix: target.prefix,
            preview,
          },
          fallbackMessage: 'retry failed jobs failed',
        },
      ),
  })
}

export const runIsActive = (job: OneShotJob) =>
  job.state === '' || job.state.toLowerCase() === 'running'

export function useQueueRetryRun(runId: string) {
  return useQuery({
    queryKey: ['queueRetryRun', runId],
    queryFn: () => getOneShotJob(runId),
    enabled: runId !== '',
    refetchInterval: (q) =>
      q.state.data && !runIsActive(q.state.data)
        ? false
        : envNumber(import.meta.env.VITE_QUEUE_RETRY_POLL_MS, DEFAULT_POLL_MS),
  })
}

/** The last result line of the run; null means the outcome is unknown. */
export function parseRetryResult(
  output: string | undefined,
): QueueRetryResult | null {
  const line = output
    ?.split('\n')
    .reverse()
    .find((l) => l.startsWith(RESULT_PREFIX))
  if (!line) return null
  try {
    const body = JSON.parse(
      line.slice(RESULT_PREFIX.length),
    ) as Partial<QueueRetryResult>
    if (typeof body.result !== 'string') return null
    return {
      result: body.result,
      retried: body.retried ?? null,
      errors: body.errors ?? null,
      remaining: body.remaining ?? null,
    }
  } catch {
    return null
  }
}

// ref: 7884078fd56d
