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

// Sent only after the user accepts that the repository may be public.
const confirmQuery = (confirmPublic?: boolean) =>
  confirmPublic ? '?confirm_public=true' : ''

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`
const incidentPath = (id: string) =>
  `/api/v1/incidents/${encodeURIComponent(id)}/postmortem/issues`

export function useErrorIssueLinks(app: string) {
  return useQuery({
    queryKey: ['repo-issues', 'error', app] as const,
    queryFn: ({ signal }) =>
      apiRequest<{ issues?: RepoIssue[] }>(`${appPath(app)}/issues`, {
        method: 'GET',
        fallbackMessage: 'list issues failed',
        signal,
      }),
  })
}

export function useOpenErrorIssue(app: string) {
  return useApiMutation({
    fn: (v: { fingerprint: string; confirmPublic?: boolean }) =>
      apiRequest<RepoIssue>(
        `${appPath(app)}/errors/${encodeURIComponent(v.fingerprint)}/issue${confirmQuery(v.confirmPublic)}`,
        { method: 'POST', fallbackMessage: 'open issue failed' },
      ),
    invalidate: [['repo-issues', 'error', app]],
  })
}

export function useActionItemIssues(incidentId: string, app: string) {
  return useQuery({
    queryKey: ['repo-issues', 'action', incidentId, app] as const,
    queryFn: ({ signal }) =>
      apiRequest<{ issues?: ActionItemIssue[] }>(
        `${incidentPath(incidentId)}?app=${encodeURIComponent(app)}`,
        { method: 'GET', fallbackMessage: 'list issues failed', signal },
      ),
    enabled: app !== '',
  })
}

export function useOpenActionItemIssue(incidentId: string, app: string) {
  return useApiMutation({
    fn: (v: { index: number; confirmPublic?: boolean }) =>
      apiRequest<RepoIssue>(
        `${incidentPath(incidentId)}${confirmQuery(v.confirmPublic)}`,
        {
          method: 'POST',
          body: { app, index: v.index },
          fallbackMessage: 'open issue failed',
        },
      ),
    invalidate: [['repo-issues', 'action', incidentId, app]],
  })
}

// ref: ef6dcdf58e36
