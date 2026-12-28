import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's nodeDisksResource.
export interface HostDisk {
  name: string
  size_bytes: number
  model?: string
  empty: boolean
  reason?: string
}

export interface HostDisks {
  supported: boolean
  reason?: string
  disks: HostDisk[]
}

export interface DiskPlan {
  disk: HostDisk
  mount_path: string
  fingerprint: string
  commands: string[]
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/disks`

export function useHostDisks(nodeId: string) {
  return useQuery({
    queryKey: ['host-disks', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<HostDisks>(path(nodeId), {
        signal,
        fallbackMessage: 'list disks failed',
      }),
    retry: false,
  })
}

export function useDiskPlan(nodeId: string, disk: string | null) {
  return useQuery({
    queryKey: ['disk-plan', nodeId, disk],
    queryFn: ({ signal }) =>
      apiRequest<DiskPlan>(
        `${path(nodeId)}/${encodeURIComponent(disk ?? '')}/plan`,
        { signal, fallbackMessage: 'preview failed' },
      ),
    enabled: disk !== null,
    retry: false,
    gcTime: 0,
  })
}

export function useFormatDisk(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (plan: DiskPlan) =>
      apiRequest<DiskPlan>(
        `${path(nodeId)}/${encodeURIComponent(plan.disk.name)}/format`,
        {
          method: 'POST',
          body: { confirm: plan.disk.name, fingerprint: plan.fingerprint },
          fallbackMessage: 'format failed',
        },
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['host-disks', nodeId] }),
  })
}
