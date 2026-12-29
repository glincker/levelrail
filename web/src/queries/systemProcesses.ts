// GET /api/v1/system/processes (internal/api/system_processes.go), root only.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface HostProcess {
  pid: number
  name: string
  rss_bytes: number
}

export interface SystemProcesses {
  supported: boolean
  total: number
  processes: HostProcess[] | null
  docker_disk?: {
    images_bytes: number
    containers_bytes: number
    volumes_bytes: number
    build_cache_bytes: number
    reclaimable_bytes: number
  }
}

export function useSystemProcesses(enabled: boolean) {
  return useQuery({
    queryKey: ['system-processes'],
    enabled,
    queryFn: async ({ signal }): Promise<SystemProcesses> => {
      const res = await fetch('/api/v1/system/processes', {
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `Loading processes failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as SystemProcesses
    },
  })
}

// ref: a89549e8db9e
