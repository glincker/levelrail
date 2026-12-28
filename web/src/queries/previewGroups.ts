// Previews of one pull request across apps: internal/api/preview_groups.go.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { previewsOverviewKey } from './previewsOverview'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface PreviewGroup {
  repo: string
  pr_number: number
  previews: { app_name: string; preview_app_id: string; status: string }[]
}

export interface PreviewGroupTeardown {
  removed: string[]
  failed?: Record<string, string>
}

export const previewGroupsKey = ['preview-groups'] as const

async function readJson<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function usePreviewGroups() {
  return useQuery<PreviewGroup[], ApiError>({
    queryKey: previewGroupsKey,
    staleTime: 15_000,
    queryFn: async ({ signal }) => {
      const groups = await readJson<PreviewGroup[] | null>(
        await fetch('/api/v1/preview-groups', { signal: readSignal(signal) }),
        'load preview groups',
      )
      return groups ?? []
    },
  })
}

export function useTeardownPreviewGroup() {
  return useApiMutation<
    PreviewGroupTeardown,
    { repo: string; pr_number: number }
  >({
    fn: async (body) =>
      readJson<PreviewGroupTeardown>(
        await fetch('/api/v1/preview-groups/teardown', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
        'remove previews',
      ),
    invalidate: [previewGroupsKey, previewsOverviewKey],
  })
}

// ref: 3df8a03f557b
