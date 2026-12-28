import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface BuildLogDiffResult {
  build_id: string
  against_id: string
  against_commit?: string
  identical: boolean
  first_divergent_stage?: {
    stage: string
    before?: string
    after?: string
    cache_after?: string
  }
  first_divergence?: { line: number; text: string; context: string[] }
  new_warnings: string[]
  new_errors: string[]
  changed_packages: { name: string; before?: string; after?: string }[]
  new_lines: number
  missing_lines: number
}

export function useBuildLogDiff(
  appName: string,
  buildId: string,
  enabled: boolean,
) {
  return useQuery<BuildLogDiffResult, Error>({
    queryKey: ['build-log-diff', appName, buildId] as const,
    queryFn: ({ signal }) =>
      apiRequest<BuildLogDiffResult>(
        `/api/v1/apps/${encodeURIComponent(appName)}/builds/${encodeURIComponent(buildId)}/log-diff`,
        { signal, fallbackMessage: 'compare build logs failed' },
      ),
    enabled,
    retry: false,
    staleTime: 60_000,
  })
}

// ref: 7d4dedc30210
