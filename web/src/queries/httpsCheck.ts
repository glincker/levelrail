// "Fix my HTTPS" findings for one domain, run only when asked for.
import { queryOptions } from '@tanstack/react-query'
import { certificatesKeys } from './certificates'
import { ensureOk, getJSON, sendJSON } from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export interface HttpsFix {
  id: string
  label: string
  cli?: string
  api?: string
  body?: Record<string, unknown>
  replaces?: string
  /** Set when the fix changes a whole zone, with every host it affects. */
  zone?: string
  hosts?: string[]
  record?: string
}

export interface HttpsFinding {
  id: string
  severity: 'ok' | 'warn' | 'error'
  title: string
  message: string
  fix?: HttpsFix
}

export interface HttpsCheck {
  domain: string
  app?: string
  checked_at: string
  status: 'ok' | 'warn' | 'error'
  findings: HttpsFinding[] | null
}

export function httpsCheckQueryOptions(domain: string) {
  return queryOptions({
    queryKey: ['https-check', domain] as const,
    queryFn: ({ signal }) =>
      getJSON<HttpsCheck>(
        `/api/v1/domains/${encodeURIComponent(domain)}/https-check`,
        'check HTTPS',
        signal,
      ),
    retry: false,
    gcTime: 0,
  })
}

/** Runs a fix the server describes as "METHOD /api/v1/..." with an optional body. */
export function useRunHttpsFix() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async ({ api, body }: { api: string; body?: HttpsFix['body'] }) => {
      const [method, path] = api.split(' ')
      if (!method || !path?.startsWith('/api/v1/')) {
        throw new Error(`unsupported fix request: ${api}`)
      }
      const res = body
        ? await sendJSON(path, method, body)
        : await fetch(path, { method })
      await ensureOk(res, 'apply fix')
    },
    invalidate: [certificatesKeys.all],
  })
}

// ref: f36ec2783482
