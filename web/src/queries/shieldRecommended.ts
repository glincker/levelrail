import { useMutation, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Recommended abuse shield for an app (internal/api/app_shield_recommended.go).

export interface ShieldRecommended {
  dry_run: boolean
  blocked?: string
  rate_per_minute: number
  burst: number
  max_concurrent: number
  block_bots: boolean
  applied: string[]
  skipped: { domain: string; reason: string }[]
}

export function useRecommendedShield(appName: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (input: {
      dryRun: boolean
      blockBots: boolean
    }): Promise<ShieldRecommended> => {
      return apiRequest<ShieldRecommended>(
        `/api/v1/apps/${encodeURIComponent(appName)}/shield/recommended`,
        {
          method: 'POST',
          body: {
            dry_run: input.dryRun,
            block_bots: input.blockBots,
          },
          fallbackMessage: 'recommended shield failed',
        },
      )
    },
    onSuccess: (data) => {
      if (!data.dry_run && data.applied.length > 0) {
        void qc.invalidateQueries({ queryKey: ['apps', appName] })
      }
    },
  })
}
