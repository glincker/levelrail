import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'

// Matches requiredChecksResponse in internal/api/pipeline_required_checks.go.
export interface RequiredCheck {
  name: string
  pipeline: string
  job?: string
}

export interface RequiredChecks {
  checks: RequiredCheck[]
  warnings: string[]
}

export const requiredChecksKeys = {
  app: (app: string) => ['pipeline-checks', app] as const,
}

export function useRequiredChecks(app: string) {
  return useQuery({
    queryKey: requiredChecksKeys.app(app),
    retry: false,
    queryFn: async (): Promise<RequiredChecks> => {
      const body = await apiRequest<Partial<RequiredChecks>>(
        `/api/v1/apps/${encodeURIComponent(app)}/pipeline-checks`,
        { fallbackMessage: 'fetch required checks failed' },
      )
      return { checks: body.checks ?? [], warnings: body.warnings ?? [] }
    },
  })
}

// ref: d514ecd24795
