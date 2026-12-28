import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface ProxmoxStatus {
  connected: boolean
  url?: string
  token_id?: string
  fingerprint?: string
}

export interface ProxmoxResource {
  type: string
  vmid?: number
  name?: string
  node: string
  storage?: string
  status: string
  mem?: number
  maxmem?: number
  disk?: number
  maxdisk?: number
}

export interface ProxmoxInventory {
  nodes: ProxmoxResource[]
  guests: (ProxmoxResource & { server_id?: string; server_name?: string })[]
  storage: ProxmoxResource[]
}

export interface ProxmoxConnect {
  url: string
  token_id: string
  secret: string
  fingerprint: string
}

const key = ['proxmox'] as const
const inventoryKey = ['proxmox', 'inventory'] as const
const BASE = '/api/v1/proxmox'

export function useProxmoxStatus(enabled: boolean) {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<ProxmoxStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch proxmox status failed',
      }),
    enabled,
    retry: false,
  })
}

export function useProxmoxInventory(enabled: boolean) {
  return useQuery({
    queryKey: inventoryKey,
    queryFn: ({ signal }) =>
      apiRequest<ProxmoxInventory>(`${BASE}/inventory`, {
        signal,
        fallbackMessage: 'fetch proxmox inventory failed',
      }),
    enabled,
    retry: false,
  })
}

export function useConnectProxmox() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: ProxmoxConnect) =>
      apiRequest<ProxmoxStatus>(BASE, {
        method: 'PUT',
        body,
        fallbackMessage: 'connect proxmox failed',
      }),
    invalidate: [key, inventoryKey],
  })
}

export function useDisconnectProxmox() {
  return useApiMutation({
    fn: () =>
      apiRequest<void>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect proxmox failed',
      }),
    invalidate: [key],
  })
}

export interface ProxmoxGuestBackup {
  vmid: number
  name: string
  state: 'ok' | 'stale' | 'failed' | 'missing'
  last_good?: string
  last_error?: string
  storage?: string
}

export interface ProxmoxBackupState {
  guests: ProxmoxGuestBackup[]
  storages: string[]
  unread?: string[]
}

const backupsKey = ['proxmox', 'backups'] as const

export function useProxmoxBackups(enabled: boolean) {
  return useQuery({
    queryKey: backupsKey,
    queryFn: ({ signal }) =>
      apiRequest<ProxmoxBackupState>(`${BASE}/backups`, {
        signal,
        fallbackMessage: 'fetch proxmox backups failed',
      }),
    enabled,
    retry: false,
  })
}

export function useProxmoxBackupNow() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ vmid, storage }: { vmid: number; storage: string }) =>
      apiRequest<{ task: string }>(`${BASE}/backups`, {
        method: 'POST',
        body: { vmid, storage, confirm: String(vmid) },
        fallbackMessage: 'start proxmox backup failed',
      }),
    invalidate: [backupsKey],
  })
}

// ref: 58fa7f07d61b
