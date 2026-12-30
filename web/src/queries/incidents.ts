import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type {
  Incident,
  IncidentChanges,
  IncidentDraftInput,
} from '../types/incident'
import { topicPollMs } from '../lib/pollTier'

export const incidentKeys = {
  all: ['incidents'] as const,
  list: () => [...incidentKeys.all, 'list'] as const,
  detail: (id: string) => [...incidentKeys.all, 'detail', id] as const,
  changes: (id: string) => [...incidentKeys.all, 'changes', id] as const,
}

// 403/404/501 mean incidents are off or the caller lacks read:sensitive; null hides the view.
export async function fetchIncidents(
  signal?: AbortSignal,
): Promise<Incident[] | null> {
  try {
    const body = await apiRequest<Incident[] | null>('/api/v1/incidents', {
      signal,
      fallbackMessage: 'fetch incidents failed',
    })
    return body ?? []
  } catch (err) {
    if (err instanceof ApiError && [403, 404, 501].includes(err.status))
      return null
    throw err
  }
}

export async function fetchIncident(
  id: string,
  signal?: AbortSignal,
): Promise<Incident> {
  return apiRequest<Incident>(`/api/v1/incidents/${encodeURIComponent(id)}`, {
    signal,
    fallbackMessage: 'fetch incident failed',
  })
}

// Saves the masked case view of a resolved incident; needs read:sensitive.
export async function downloadIncidentCase(id: string): Promise<void> {
  const res = await fetch(`/api/v1/incidents/${encodeURIComponent(id)}/case`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${String(res.status)}`),
    )
  }
  const url = URL.createObjectURL(await res.blob())
  const link = document.createElement('a')
  link.href = url
  link.download = `incident-${id}-case.json`
  link.click()
  // Revoking at once can cancel the download in some browsers.
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

export function useIncidents() {
  return useQuery({
    queryKey: incidentKeys.list(),
    queryFn: ({ signal }) => fetchIncidents(signal),
    retry: false,
    refetchInterval: () => topicPollMs('steady', 'incidents'),
  })
}

export function useIncident(id: string | null) {
  return useQuery({
    queryKey: incidentKeys.detail(id ?? ''),
    queryFn: ({ signal }) => fetchIncident(id ?? '', signal),
    enabled: id !== null,
    retry: false,
  })
}

async function fetchIncidentChanges(
  id: string,
  signal?: AbortSignal,
): Promise<IncidentChanges> {
  return apiRequest<IncidentChanges>(
    `/api/v1/incidents/${encodeURIComponent(id)}/timeline`,
    { fallbackMessage: 'fetch changes failed', signal },
  )
}

export function useIncidentChanges(id: string) {
  return useQuery({
    queryKey: incidentKeys.changes(id),
    queryFn: ({ signal }) => fetchIncidentChanges(id, signal),
    retry: false,
  })
}

async function send(
  path: string,
  method: 'POST' | 'PUT',
  body?: unknown,
): Promise<void> {
  const res = await fetch(`/api/v1/incidents/${path}`, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `incident request failed: ${res.status}`),
    )
  }
}

function useIncidentMutation<V>(run: (v: V) => Promise<void>) {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, V>({
    mutationFn: run,
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: incidentKeys.all })
    },
  })
}

export const useAckIncident = () =>
  useIncidentMutation((id: string) =>
    send(`${encodeURIComponent(id)}/ack`, 'POST'),
  )

export const useResolveIncident = () =>
  useIncidentMutation((id: string) =>
    send(`${encodeURIComponent(id)}/resolve`, 'POST'),
  )

export const useAddIncidentNote = () =>
  useIncidentMutation((v: { id: string; body: string }) =>
    send(`${encodeURIComponent(v.id)}/notes`, 'POST', { body: v.body }),
  )

export const useSaveIncidentDraft = () =>
  useIncidentMutation((v: { id: string; draft: IncidentDraftInput }) =>
    send(`${encodeURIComponent(v.id)}/draft`, 'PUT', v.draft),
  )

export const usePublishIncident = () =>
  useIncidentMutation((v: { id: string; updatedAt: string }) =>
    send(`${encodeURIComponent(v.id)}/publish`, 'POST', {
      updated_at: v.updatedAt,
    }),
  )
