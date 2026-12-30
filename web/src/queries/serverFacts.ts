// Root only reads of internal/api/host_facts.go. See docs/server-facts.md.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface HostFacts {
  failed_services: {
    supported: boolean
    note?: string
    failed: { name: string; description: string; command: string }[]
  }
  conntrack: {
    supported: boolean
    used: number
    limit: number
    percent: number
    warn_percent: number
    warn: boolean
    fix?: string
  }
  zombies: {
    supported: boolean
    total: number
    parents: {
      pid: number
      name: string
      count: number
      container?: string
      app?: string
      advice: string
    }[]
  }
}

export interface FolderReport {
  path: string
  bytes: number
  folders: { path: string; bytes: number }[]
  timed_out: boolean
  depth_capped: boolean
  unreadable: number
  other_filesystems: number
}

export function useHostFacts() {
  return useQuery({
    queryKey: ['system', 'host-facts'],
    queryFn: ({ signal }) =>
      apiRequest<HostFacts>('/api/v1/system/host-facts', {
        signal,
        fallbackMessage: 'load server facts failed',
      }),
  })
}

// Scans only for a path the user asked for: a walk is expensive and one runs at a time.
export function useDiskFolders(path: string | null) {
  return useQuery({
    queryKey: ['system', 'disk-folders', path],
    queryFn: ({ signal }) =>
      apiRequest<FolderReport>(
        `/api/v1/system/disk/folders?path=${encodeURIComponent(path ?? '')}`,
        { signal, fallbackMessage: 'scan folders failed' },
      ),
    enabled: path !== null,
    retry: false,
    staleTime: Infinity,
  })
}

// ref: b409c81c4e97
