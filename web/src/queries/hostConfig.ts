import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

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
  safe_lines?: string[]
}

const BASE = '/api/v1/host-config/snapshots'
const KEY = ['host-config'] as const

function call<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    signal,
    fallbackMessage: 'request failed',
  })
}

export function useHostConfigSnapshots() {
  return useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      call<HostConfigSnapshot[]>(BASE, undefined, undefined, signal),
    retry: false,
  })
}

export function useHostConfigFiles(id: string) {
  return useQuery({
    queryKey: [...KEY, id, 'files'],
    enabled: id !== '',
    queryFn: ({ signal }) =>
      call<HostConfigFile[]>(
        `${BASE}/${encodeURIComponent(id)}/files`,
        undefined,
        undefined,
        signal,
      ),
  })
}

export function useHostConfigPreview(id: string, path: string) {
  return useQuery({
    queryKey: [...KEY, id, 'preview', path],
    enabled: id !== '' && path !== '',
    gcTime: 0,
    queryFn: ({ signal }) =>
      call<HostConfigPreview>(
        `${BASE}/${encodeURIComponent(id)}/preview?path=${encodeURIComponent(path)}`,
        undefined,
        undefined,
        signal,
      ),
  })
}

export function useCaptureHostConfig() {
  return useApiMutation({
    fn: () => call<{ changed: boolean }>(BASE, 'POST'),
    invalidate: [KEY],
  })
}

export function useRestoreHostConfigFile() {
  return useApiMutation({
    fn: ({ id, path }: { id: string; path: string }) =>
      call<void>(`${BASE}/${encodeURIComponent(id)}/restore`, 'POST', {
        path,
        confirm: path,
      }),
    invalidate: [KEY],
  })
}

// ref: 44e6dfec4308
