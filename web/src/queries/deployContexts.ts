import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { ContextConfig, EffectiveConfig } from '../types/deployContext'

export const deployContextKeys = {
  all: ['deploy-contexts'] as const,
  list: (app: string) => [...deployContextKeys.all, app, 'list'] as const,
  effective: (app: string, context: string, branch: string) =>
    [...deployContextKeys.all, app, 'effective', context, branch] as const,
}

function base(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}`
}

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function useContextConfigs(app: string) {
  return useQuery({
    queryKey: deployContextKeys.list(app),
    queryFn: async ({ signal }): Promise<ContextConfig[]> => {
      return (
        (await apiRequest<ContextConfig[] | null>(`${base(app)}/contexts`, {
          fallbackMessage: 'fetch contexts failed',
          signal,
        })) ?? []
      )
    },
  })
}

export function useEffectiveConfig(
  app: string,
  context: string,
  branch: string,
) {
  return useQuery({
    queryKey: deployContextKeys.effective(app, context, branch),
    queryFn: async ({ signal }): Promise<EffectiveConfig> => {
      const q = new URLSearchParams({ context })
      if (branch) q.set('branch', branch)
      return apiRequest<EffectiveConfig>(
        `${base(app)}/effective-config?${q.toString()}`,
        { fallbackMessage: 'fetch effective config failed', signal },
      )
    },
  })
}

export function useSaveContextConfig(app: string) {
  const queryClient = useQueryClient()
  return useMutation<ContextConfig, ApiError, ContextConfig>({
    mutationFn: async (cfg) => {
      return apiRequest<ContextConfig>(`${base(app)}/contexts`, {
        method: 'PUT',
        body: cfg,
        fallbackMessage: 'save context failed',
      })
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: deployContextKeys.all }),
  })
}

export function useClearContextConfig(app: string) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: async (context) => {
      const res = await fetch(
        `${base(app)}/contexts?context=${encodeURIComponent(context)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) throw await failure(res, 'clear context')
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: deployContextKeys.all }),
  })
}
