// Per app deploy time budget: GET/PUT /api/v1/apps/{name}/deploy-budget.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface DeployBudget {
  app: string
  /** 0 when the app has no budget. */
  budget_seconds: number
}

const url = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/deploy-budget`

const budgetKey = (app: string) => ['deploy-budget', app] as const

const fallbackMessage = 'deploy budget failed'

export function useDeployBudget(app: string) {
  return useQuery({
    queryKey: budgetKey(app),
    queryFn: ({ signal }) =>
      apiRequest<DeployBudget>(url(app), { fallbackMessage, signal }),
    enabled: app !== '',
    retry: false,
  })
}

export function useSetDeployBudget(app: string) {
  const qc = useQueryClient()
  return useApiMutation<DeployBudget, number, ApiError>({
    fn: (seconds) =>
      apiRequest<DeployBudget>(url(app), {
        method: 'PUT',
        body: { budget_seconds: seconds },
        fallbackMessage,
      }),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(budgetKey(app), data)
    },
  })
}

// ref: 8eb61f9bf8f5
