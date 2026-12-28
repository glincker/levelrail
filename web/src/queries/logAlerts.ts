// Log rules over several sources: GET/POST/DELETE /api/v1/log-alerts.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AlertRule, CreateAlertRuleRequest } from '../types/alerts'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const logAlertKeys = { list: ['log-alerts'] as const }

export interface LogAlertPreview {
  matched: number
  fires: number
  sources: { source: string; lines: number; matched: number }[]
  silent: string[]
  samples: string[]
  partial: boolean
}

async function send(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(`/api/v1/log-alerts${path}`, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `log alerts failed: ${res.status}`),
    )
  }
  return res
}

function post(path: string, body: CreateAlertRuleRequest) {
  return send(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function useLogAlerts() {
  return useQuery({
    queryKey: logAlertKeys.list,
    queryFn: async ({ signal }) =>
      (await (
        await send('', { signal: readSignal(signal) })
      ).json()) as AlertRule[],
    // A caller without root gets 403, which hides the section.
    retry: false,
  })
}

export function useCreateLogAlert() {
  return useApiMutation({
    fn: async (req: CreateAlertRuleRequest) =>
      (await (await post('', req)).json()) as AlertRule,
    invalidate: [logAlertKeys.list],
  })
}

export function usePreviewLogAlert() {
  return useApiMutation({
    fn: async (req: CreateAlertRuleRequest) =>
      (await (await post('/preview', req)).json()) as LogAlertPreview,
    invalidate: [],
  })
}

export function useDeleteLogAlert() {
  return useApiMutation({
    fn: async (id: string) => {
      await send(`/${encodeURIComponent(id)}`, { method: 'DELETE' })
    },
    invalidate: [logAlertKeys.list],
  })
}

// ref: 7d9b4e6f1358
