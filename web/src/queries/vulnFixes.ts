import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface VulnFix {
  package: string
  from: string
  to: string
  major_change: boolean
  severity: string
  path: string
  diff: { op: string; text: string; line: number }[]
  note?: string
  digest: string
}

export interface VulnFixesResult {
  deployment_id?: string
  fixes: VulnFix[]
  reason?: string
}

export interface VulnFixPullRequest {
  pull_request?: { number: number; url: string }
  branch: string
}

const url = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/vuln-fixes`

export function useVulnFixes(
  appName: string,
  deploymentId: string,
  enabled: boolean,
) {
  return useQuery<VulnFixesResult, Error>({
    queryKey: ['vuln-fixes', appName, deploymentId] as const,
    queryFn: ({ signal }) =>
      apiRequest<VulnFixesResult>(
        `${url(appName)}?deployment_id=${encodeURIComponent(deploymentId)}`,
        { signal, fallbackMessage: 'check for dependency fixes failed' },
      ),
    enabled,
    retry: false,
  })
}

export function useOpenVulnFix(appName: string) {
  return useApiMutation<
    VulnFixPullRequest,
    { deployment_id: string; package: string; digest: string }
  >({
    fn: (body) =>
      apiRequest<VulnFixPullRequest>(`${url(appName)}/pull-request`, {
        method: 'POST',
        body,
        fallbackMessage: 'open pull request failed',
      }),
    invalidate: [],
  })
}

// ref: 90e9d4f693f6
