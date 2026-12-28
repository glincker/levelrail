import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { HostFirewall } from '../types/hostFirewall'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { systemDoctorKeys } from './systemDoctor'

export const hostFirewallKeys = {
  all: ['host-firewall'] as const,
}

export async function fetchHostFirewall(
  signal?: AbortSignal,
): Promise<HostFirewall> {
  return apiRequest<HostFirewall>('/api/v1/firewall/host', {
    fallbackMessage: 'fetch host firewall failed',
    signal,
  })
}

export function useHostFirewall() {
  return useQuery({
    queryKey: hostFirewallKeys.all,
    queryFn: ({ signal }) => fetchHostFirewall(signal),
    staleTime: 10_000,
  })
}

export interface SetHostFirewallInput {
  enable: boolean
  dryRun?: boolean
}

export async function setHostFirewall({
  enable,
  dryRun = false,
}: SetHostFirewallInput): Promise<HostFirewall> {
  return apiRequest<HostFirewall>(
    `/api/v1/firewall/host/${enable ? 'enable' : 'disable'}`,
    {
      method: 'POST',
      body: { dry_run: dryRun },
      fallbackMessage: 'set host firewall failed',
    },
  )
}

export function useSetHostFirewall() {
  const queryClient = useQueryClient()
  return useMutation<HostFirewall, ApiError, SetHostFirewallInput>({
    mutationFn: setHostFirewall,
    onSuccess: (_data, input) => {
      if (input.dryRun) return
      void queryClient.invalidateQueries({ queryKey: hostFirewallKeys.all })
      void queryClient.invalidateQueries({ queryKey: systemDoctorKeys.all })
    },
  })
}
