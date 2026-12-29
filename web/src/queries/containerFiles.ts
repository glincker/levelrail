import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// GET /api/v1/apps/{name}/container-files (internal/api/routes_container_files.go).
export interface ContainerFileEntry {
  name: string
  type: 'file' | 'dir' | 'symlink' | 'other'
  size: number
  mode: string
  mtime: string
}

export interface ContainerFileListing {
  path: string
  entries: ContainerFileEntry[]
  truncated?: boolean
}

export const containerFileKeys = {
  list: (app: string, path: string) => ['container-files', app, path] as const,
}

export function containerFilesQueryOptions(app: string, path: string) {
  return queryOptions({
    queryKey: containerFileKeys.list(app, path),
    queryFn: async ({ signal }): Promise<ContainerFileListing> => {
      return apiRequest<ContainerFileListing>(
        `/api/v1/apps/${encodeURIComponent(app)}/container-files?path=${encodeURIComponent(path)}`,
        { signal, fallbackMessage: 'list files failed' },
      )
    },
    retry: false,
  })
}

export function useContainerFiles(app: string, path: string, enabled: boolean) {
  return useQuery({ ...containerFilesQueryOptions(app, path), enabled })
}

export function containerFileDownloadUrl(app: string, path: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/container-files/download?path=${encodeURIComponent(path)}`
}

// ref: 5a766328582c
