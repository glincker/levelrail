import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'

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
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/pipeline-checks`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch required checks failed: ${String(res.status)}`,
          ),
        )
      }
      const body = (await res.json()) as Partial<RequiredChecks>
      return { checks: body.checks ?? [], warnings: body.warnings ?? [] }
    },
  })
}

// ref: d514ecd24795
