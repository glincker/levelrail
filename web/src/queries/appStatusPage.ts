import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface AppStatusPage {
  app: string
  enabled: boolean
  title: string
  page_enabled: boolean
  public_path: string
}

const url = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/status-page`

async function parse(res: Response): Promise<AppStatusPage> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `app status page: ${res.status}`),
    )
  }
  return (await res.json()) as AppStatusPage
}

export function useAppStatusPage(app: string) {
  return useQuery({
    queryKey: ['status-page', 'app', app],
    queryFn: async ({ signal }) =>
      parse(await fetch(url(app), { signal: readSignal(signal) })),
    retry: false,
  })
}

export function useSetAppStatusPage(app: string) {
  return useApiMutation({
    fn: async (enabled: boolean) =>
      parse(
        await fetch(url(app), {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled }),
        }),
      ),
    invalidate: [['status-page']],
  })
}

// ref: b30bb35e5620
