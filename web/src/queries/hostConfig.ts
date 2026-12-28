import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface HostConfigSnapshot {
  id: string
  files: number
  created_at: string
}

export interface HostConfigFile {
  path: string
  redacted: boolean
}

export interface HostConfigPreview {
  lines: { op: '+' | '-'; text: string }[]
}

const BASE = '/api/v1/host-config/snapshots'
const KEY = ['host-config'] as const

async function call<T>(path: string, method = 'GET', body?: unknown) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

export function useHostConfigSnapshots() {
  return useQuery({
    queryKey: KEY,
    queryFn: () => call<HostConfigSnapshot[]>(BASE),
    retry: false,
  })
}

export function useHostConfigFiles(id: string) {
  return useQuery({
    queryKey: [...KEY, id, 'files'],
    enabled: id !== '',
    queryFn: () =>
      call<HostConfigFile[]>(`${BASE}/${encodeURIComponent(id)}/files`),
  })
}

export function useHostConfigPreview(id: string, path: string) {
  return useQuery({
    queryKey: [...KEY, id, 'preview', path],
    enabled: id !== '' && path !== '',
    gcTime: 0,
    queryFn: () =>
      call<HostConfigPreview>(
        `${BASE}/${encodeURIComponent(id)}/preview?path=${encodeURIComponent(path)}`,
      ),
  })
}

export function useCaptureHostConfig() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => call<{ changed: boolean }>(BASE, 'POST'),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: KEY })
    },
  })
}

export function useRestoreHostConfigFile() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ id, path }: { id: string; path: string }) =>
      call<void>(`${BASE}/${encodeURIComponent(id)}/restore`, 'POST', {
        path,
        confirm: path,
      }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: KEY })
    },
  })
}
