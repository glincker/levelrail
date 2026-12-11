// Compose projects in a folder on the server (internal/api/adopt_folders.go).
// Only env names are returned, never values.

import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AdoptNote } from './adoptDiscovery'
import { useApiMutation } from './useApiMutation'

export interface AdoptFolderVolume {
  service: string
  kind: 'copy' | 'reuse'
  source: string
  dest?: string
  target: string
  missing?: boolean
}

export interface AdoptFolderProject {
  name: string
  app_name: string
  path: string
  compose_file: string
  services: { name: string; image: string }[]
  volumes: AdoptFolderVolume[]
  env: { name: string; secret: boolean }[]
  warnings: AdoptNote[]
  blockers: AdoptNote[]
  running: boolean
}

export interface AdoptFolderScan {
  root: string
  projects: AdoptFolderProject[]
  truncated: boolean
}

export interface AdoptFolderResult {
  app: string
  services: string[]
  volumes: {
    source: string
    dest: string
    status: 'copied' | 'missing' | 'failed'
    error?: string
  }[]
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, { credentials: 'same-origin', ...init })
  if (!res.ok)
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  return (await res.json()) as T
}

export function useScanFolder() {
  return useApiMutation({
    fn: (path: string) =>
      request<AdoptFolderScan>(
        `/api/v1/migration/adopt/folders?${new URLSearchParams({ path })}`,
      ),
    invalidate: [],
  })
}

export function useMoveFolderProject() {
  return useApiMutation({
    fn: (input: { path: string; project: string; name: string }) =>
      request<AdoptFolderResult>('/api/v1/migration/adopt/folders/apply', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...input, confirm: true }),
      }),
    invalidate: [['apps']],
  })
}

// ref: bbdf348b8a48
