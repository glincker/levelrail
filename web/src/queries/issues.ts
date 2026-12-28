import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type RepoIssue = {
  number: number
  url: string
  ref: string
  existing: boolean
}

export type ActionItemIssue = RepoIssue & { index: number; item: string }

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`
const incidentPath = (id: string) =>
  `/api/v1/incidents/${encodeURIComponent(id)}/postmortem/issues`

export function useErrorIssueLinks(app: string) {
  return useQuery({
    queryKey: ['repo-issues', 'error', app] as const,
    queryFn: () =>
      apiRequest<{ issues?: RepoIssue[] }>(`${appPath(app)}/issues`, {
        method: 'GET',
        fallbackMessage: 'list issues failed',
      }),
  })
}

export function useOpenErrorIssue(app: string) {
  return useApiMutation({
    fn: (fingerprint: string) =>
      apiRequest<RepoIssue>(
        `${appPath(app)}/errors/${encodeURIComponent(fingerprint)}/issue`,
        { method: 'POST', fallbackMessage: 'open issue failed' },
      ),
    invalidate: [['repo-issues', 'error', app]],
  })
}

export function useActionItemIssues(incidentId: string, app: string) {
  return useQuery({
    queryKey: ['repo-issues', 'action', incidentId, app] as const,
    queryFn: () =>
      apiRequest<{ issues?: ActionItemIssue[] }>(
        `${incidentPath(incidentId)}?app=${encodeURIComponent(app)}`,
        { method: 'GET', fallbackMessage: 'list issues failed' },
      ),
    enabled: app !== '',
  })
}

export function useOpenActionItemIssue(incidentId: string, app: string) {
  return useApiMutation({
    fn: (index: number) =>
      apiRequest<RepoIssue>(incidentPath(incidentId), {
        method: 'POST',
        body: { app, index },
        fallbackMessage: 'open issue failed',
      }),
    invalidate: [['repo-issues', 'action', incidentId, app]],
  })
}
