import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import type {
  AdoptInput,
  AdoptJob,
  ProviderFirewall,
  ProviderMachinesResponse,
} from '../types/providerPool'
import { useApiMutation } from './useApiMutation'

const BASE = '/api/v1/cloud-accounts'
const POOL = '/api/v1/provider-pool'
const enc = encodeURIComponent

export const providerPoolKeys = {
  all: ['provider-pool'] as const,
  machines: (id: string) => [...providerPoolKeys.all, 'machines', id] as const,
  firewall: (id: string, mid: string) =>
    [...providerPoolKeys.all, 'firewall', id, mid] as const,
  job: (jid: string) => [...providerPoolKeys.all, 'job', jid] as const,
}

export function useProviderMachines(id: string, enabled: boolean) {
  return useQuery({
    queryKey: providerPoolKeys.machines(id),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<ProviderMachinesResponse>(`${BASE}/${enc(id)}/machines`, {
        fallbackMessage: 'load machines failed',
        signal,
      }),
  })
}

// Asks the provider again; the server keeps a minimum gap so this cannot hammer it.
export function useRefreshProviderMachines(id: string) {
  const qc = useQueryClient()
  return useApiMutation<ProviderMachinesResponse>({
    fn: () =>
      apiRequest<ProviderMachinesResponse>(
        `${BASE}/${enc(id)}/machines?refresh=1`,
        { fallbackMessage: 'refresh machines failed' },
      ),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(providerPoolKeys.machines(id), data)
    },
  })
}

export function useAdoptMachines(id: string) {
  return useApiMutation<AdoptJob, AdoptInput>({
    fn: (input) =>
      apiRequest<AdoptJob>(`${BASE}/${enc(id)}/machines/adopt`, {
        method: 'POST',
        body: input,
        fallbackMessage: 'adopt machines failed',
      }),
    invalidate: [],
    meta: { errorToast: false },
  })
}

// Polls while the job is still working; stops on its own once it settles.
export function useAdoptionJob(jid: string | null) {
  return useQuery({
    queryKey: providerPoolKeys.job(jid ?? ''),
    enabled: jid !== null,
    queryFn: ({ signal }) =>
      apiRequest<AdoptJob>(`${POOL}/adoptions/${enc(jid ?? '')}`, {
        fallbackMessage: 'load adoption failed',
        signal,
      }),
    refetchInterval: (q) =>
      q.state.data &&
      (q.state.data.state === 'done' || q.state.data.state === 'cancelled')
        ? false
        : pollMs('live'),
  })
}

export function useCancelAdoption(id: string) {
  return useApiMutation<AdoptJob, string>({
    fn: (jid) =>
      apiRequest<AdoptJob>(`${POOL}/adoptions/${enc(jid)}/cancel`, {
        method: 'POST',
        fallbackMessage: 'cancel adoption failed',
      }),
    invalidate: (_jid, job) => [
      providerPoolKeys.job(job.id),
      providerPoolKeys.machines(id),
    ],
  })
}

export function useProviderFirewall(id: string, mid: string, enabled: boolean) {
  return useQuery({
    queryKey: providerPoolKeys.firewall(id, mid),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<ProviderFirewall>(
        `${BASE}/${enc(id)}/machines/${enc(mid)}/firewall`,
        { fallbackMessage: 'load firewall failed', signal },
      ),
  })
}

export function useSyncProviderFirewall(id: string, mid: string) {
  return useApiMutation<ProviderFirewall, string>({
    fn: (firewallId) =>
      apiRequest<ProviderFirewall>(
        `${BASE}/${enc(id)}/machines/${enc(mid)}/firewall/sync`,
        {
          method: 'POST',
          body: { firewall_id: firewallId },
          fallbackMessage: 'sync firewall failed',
        },
      ),
    invalidate: [providerPoolKeys.firewall(id, mid)],
    meta: { errorToast: false },
  })
}

// Stop and restart of a machine that backs a node need the node name as confirm.
export function useProviderMachinePower(id: string) {
  return useApiMutation<
    { status: string },
    { mid: string; action: 'stop' | 'reboot'; confirm?: string }
  >({
    fn: ({ mid, action, confirm }) =>
      apiRequest<{ status: string }>(
        `${BASE}/${enc(id)}/instances/${enc(mid)}/actions`,
        {
          method: 'POST',
          body: { action, confirm },
          fallbackMessage: 'machine action failed',
        },
      ),
    invalidate: [providerPoolKeys.machines(id)],
    meta: { errorToast: false },
  })
}

export function useHostingerConnect() {
  return useApiMutation<
    { id: string; label: string },
    { label: string; token: string }
  >({
    fn: ({ label, token }) =>
      apiRequest<{ id: string; label: string }>(BASE, {
        method: 'POST',
        body: {
          provider: 'hostinger',
          method: 'api_token',
          label,
          token,
          verify: true,
        },
        fallbackMessage: 'connect hostinger failed',
      }),
    invalidate: [['cloud-accounts']],
    meta: { errorToast: false },
  })
}

// ref: c2bdd205e1e2
