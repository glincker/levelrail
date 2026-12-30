import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface DeployStatement {
  id: string
  query: string
  change: 'new' | 'slower'
  calls: number
  mean_ms: number
  before_mean_ms: number | null
}

export interface DeployStatementDatabase {
  database: string
  status: 'ok' | 'unknown'
  reason_code?: string
  baseline_at: string | null
  until_at: string | null
  compared: number
  statements: DeployStatement[]
}

export interface DeployStatements {
  min_calls: number
  databases: DeployStatementDatabase[]
}

export function useDeployStatements(app: string, deployId: string) {
  return useQuery({
    queryKey: ['deployStatements', app, deployId],
    queryFn: async ({ signal }) => {
      const body = await apiRequest<DeployStatements>(
        `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(deployId)}/queries`,
        { signal, fallbackMessage: 'load database statements failed' },
      )
      if (!Array.isArray(body?.databases))
        throw new Error('database statements returned an unknown answer')
      return body
    },
    retry: false,
  })
}

// ref: d3f64ee81c9e
