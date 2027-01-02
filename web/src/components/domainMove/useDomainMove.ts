import { ApiError, readErrorMessage } from '../../lib/apiError'
import { domainKeys } from '../../queries/domains'
import { useApiMutation } from '../../queries/useApiMutation'

export interface MoveRequest {
  domain: string
  from: string
  to: string
}

// Matches domainLifecycleResponse in internal/api/parked_domains.go.
export interface MoveResult {
  domain: string
  from?: string
  to?: string
  applied: boolean
  requires_confirmation?: boolean
  message?: string
}

async function post(req: MoveRequest, confirm: boolean): Promise<MoveResult> {
  const res = await fetch('/api/v1/domains/move', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...req, confirm }),
  })
  // Without confirm the server answers 409 with the plan, not a failure.
  if (res.ok || (res.status === 409 && !confirm)) {
    const body = (await res.json()) as MoveResult
    if (res.ok || body.requires_confirmation) return body
    throw new ApiError(res.status, body.message ?? 'move domain failed')
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `move domain failed: ${String(res.status)}`),
  )
}

export function useCheckDomainMove() {
  return useApiMutation<MoveResult, MoveRequest>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (req) => post(req, false),
  })
}

export function useApplyDomainMove() {
  return useApiMutation<MoveResult, MoveRequest>({
    meta: { errorToast: false },
    invalidate: [domainKeys.all],
    fn: (req) => post(req, true),
  })
}

// The API answers a CSV attachment; we hand it to the browser as a download.
export function useExportDomains() {
  return useApiMutation<void>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async () => {
      // Not apiRequest: the reply is a CSV file.
      const res = await fetch('/api/v1/domains/export')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `export domains failed: ${String(res.status)}`,
          ),
        )
      }
      const url = URL.createObjectURL(await res.blob())
      const a = document.createElement('a')
      a.href = url
      a.download = 'domains.csv'
      a.click()
      URL.revokeObjectURL(url)
    },
  })
}

// ref: d5dda5ba9938
