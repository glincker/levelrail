import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  CustomDashboard,
  DashboardDoc,
  DashboardTemplate,
  DashboardWrite,
} from '../types/dashboards'
import { useApiMutation } from './useApiMutation'

export const dashboardKeys = {
  all: ['custom-dashboards'] as const,
  list: () => [...dashboardKeys.all, 'list'] as const,
  templates: () => [...dashboardKeys.all, 'templates'] as const,
}

async function request<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

function jsonInit(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function dashboardListQueryOptions() {
  return queryOptions({
    queryKey: dashboardKeys.list(),
    queryFn: ({ signal }) =>
      request<CustomDashboard[]>(
        '/api/v1/dashboards',
        { signal },
        'list dashboards',
      ),
    staleTime: 15_000,
  })
}

export function useDashboards() {
  return useQuery(dashboardListQueryOptions())
}

export function useDashboardTemplates() {
  return useQuery({
    queryKey: dashboardKeys.templates(),
    queryFn: ({ signal }) =>
      request<DashboardTemplate[]>(
        '/api/v1/dashboards/templates',
        { signal },
        'load dashboard templates',
      ),
    staleTime: Infinity,
  })
}

export function useCreateDashboard() {
  return useApiMutation({
    fn: (body: DashboardWrite) =>
      request<CustomDashboard>(
        '/api/v1/dashboards',
        jsonInit('POST', body),
        'create dashboard',
      ),
    invalidate: [dashboardKeys.list()],
  })
}

export function useUpdateDashboard() {
  return useApiMutation({
    fn: ({ id, body }: { id: string; body: DashboardWrite }) =>
      request<CustomDashboard>(
        `/api/v1/dashboards/${encodeURIComponent(id)}`,
        jsonInit('PUT', body),
        'save dashboard',
      ),
    invalidate: [dashboardKeys.list()],
  })
}

export function useDeleteDashboard() {
  return useApiMutation({
    fn: (id: string) =>
      request<void>(
        `/api/v1/dashboards/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
        'delete dashboard',
      ),
    invalidate: [dashboardKeys.list()],
  })
}

const importInit = (text: string): RequestInit => ({
  method: 'POST',
  headers: { 'Content-Type': 'text/plain' },
  body: text,
})

/** Validate YAML or JSON on the server and return the parsed document without saving it. */
export function previewDashboardImport(
  text: string,
  signal?: AbortSignal,
): Promise<DashboardDoc> {
  return request<DashboardDoc>(
    '/api/v1/dashboards/import?preview=1',
    { ...importInit(text), signal },
    'preview dashboard',
  )
}

const urlInit = (url: string, signal?: AbortSignal): RequestInit => ({
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ url }),
  signal,
})

/** Fetch a board file from an https address on the server and return the parsed document without saving it. */
export function previewDashboardUrl(
  url: string,
  signal?: AbortSignal,
): Promise<DashboardDoc> {
  return request<DashboardDoc>(
    '/api/v1/dashboards/import-url?preview=1',
    urlInit(url, signal),
    'preview dashboard',
  )
}

/** Download a board as YAML from the server, which owns the stable key order. */
export async function fetchDashboardYaml(id: string): Promise<string> {
  const res = await fetch(
    `/api/v1/dashboards/${encodeURIComponent(id)}/export?format=yaml`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export dashboard failed: ${res.status}`),
    )
  }
  return res.text()
}

export function useImportDashboard() {
  return useApiMutation({
    fn: (text: string) =>
      request<CustomDashboard>(
        '/api/v1/dashboards/import',
        importInit(text),
        'import dashboard',
      ),
    invalidate: [dashboardKeys.list()],
  })
}

export function useImportDashboardUrl() {
  return useApiMutation({
    fn: (url: string) =>
      request<CustomDashboard>(
        '/api/v1/dashboards/import-url',
        urlInit(url),
        'import dashboard',
      ),
    invalidate: [dashboardKeys.list()],
  })
}
