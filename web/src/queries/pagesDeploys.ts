import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { fetchAllPages } from '../lib/fetchAllPages'
import { appKeys } from './apps'

export interface PagesDeploy {
  id: string
  status: string
  url?: string
  live: boolean
  promotable: boolean
}

export const pagesDeployKeys = {
  list: (name: string) => [...appKeys.detail(name), 'pages-deploys'] as const,
}

export function pagesDeploysQueryOptions(name: string) {
  return queryOptions({
    queryKey: pagesDeployKeys.list(name),
    queryFn: async ({ signal }): Promise<PagesDeploy[]> => {
      const pages = await fetchAllPages<{ deploys?: PagesDeploy[] }>(
        `/api/v1/static-sites/${encodeURIComponent(name)}/deploys`,
        (b) => b.deploys?.length ?? 0,
        'list deploys',
        [],
        signal,
      )
      return pages.flatMap((b) => b.deploys ?? [])
    },
  })
}

/** Resolves to the API's serving field: 'pending' while the ingress has not yet picked up the new files. */
export function usePromoteDeploy(name: string) {
  const queryClient = useQueryClient()
  return useMutation<string, ApiError, string>({
    mutationFn: async (deployId) => {
      const res = await fetch(
        `/api/v1/static-sites/${encodeURIComponent(name)}/deploys/${encodeURIComponent(deployId)}/promote`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `promote failed: ${res.status}`),
        )
      }
      const body = (await res.json().catch(() => ({}))) as { serving?: string }
      return body.serving ?? 'live'
    },
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: appKeys.detail(name) }),
  })
}
