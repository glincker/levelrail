// Compose projects in a folder on the server (internal/api/adopt_folders.go).
// Only env names are returned, never values.

import type { AdoptNote } from './adoptDiscovery'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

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

export function useScanFolder() {
  return useApiMutation({
    fn: (path: string) =>
      apiRequest<AdoptFolderScan>(
        `/api/v1/migration/adopt/folders?${new URLSearchParams({ path })}`,
        { fallbackMessage: 'adopt folders request failed' },
      ),
    invalidate: [],
  })
}

export function useMoveFolderProject() {
  return useApiMutation({
    fn: (input: { path: string; project: string; name: string }) =>
      apiRequest<AdoptFolderResult>('/api/v1/migration/adopt/folders/apply', {
        method: 'POST',
        body: { ...input, confirm: true },
        fallbackMessage: 'adopt folders request failed',
      }),
    invalidate: [['apps']],
  })
}

// ref: bbdf348b8a48
