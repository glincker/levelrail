import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type {
  ConnectionProfile,
  ConnectionProfileInput,
  ProfileImportInput,
  ProfileImportResult,
  SealedExportInput,
  SealedExportResult,
  TrustedInstancesResponse,
} from '../types/connectionProfiles'
import { useApiMutation } from './useApiMutation'

const BASE = '/api/v1/connection-profiles'
const STEP_UP_SCOPE = 'connection-profiles'
const enc = encodeURIComponent

export const connectionProfileKeys = {
  all: ['connection-profiles'] as const,
  list: () => [...connectionProfileKeys.all, 'list'] as const,
  trusted: () => [...connectionProfileKeys.all, 'trusted'] as const,
}

export function useConnectionProfiles() {
  return useQuery({
    queryKey: connectionProfileKeys.list(),
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<ConnectionProfile[]>(BASE, {
        fallbackMessage: 'load connection profiles failed',
        signal,
      }),
  })
}

export function useTrustedInstances(enabled: boolean) {
  return useQuery({
    queryKey: connectionProfileKeys.trusted(),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<TrustedInstancesResponse>(`${BASE}/trusted-instances`, {
        fallbackMessage: 'load trusted instances failed',
        signal,
      }),
  })
}

export function useCreateConnectionProfile() {
  return useApiMutation<ConnectionProfile, ConnectionProfileInput>({
    fn: (input) =>
      apiRequest<ConnectionProfile>(BASE, {
        method: 'POST',
        body: input,
        fallbackMessage: 'create connection profile failed',
      }),
    invalidate: [connectionProfileKeys.all],
  })
}

export function useDeleteConnectionProfile() {
  return useApiMutation<null, string>({
    fn: (id) =>
      apiRequest<null>(`${BASE}/${enc(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete connection profile failed',
      }),
    invalidate: [connectionProfileKeys.all],
  })
}

export function useExportConnectionProfiles() {
  return useApiMutation<unknown>({
    fn: () =>
      apiRequest<unknown>(`${BASE}/export`, {
        fallbackMessage: 'export connection profiles failed',
      }),
    invalidate: [],
  })
}

// The sealed export needs a fresh step-up, so the password is sent to the grant route first.
export function useSealedExport() {
  return useApiMutation<SealedExportResult, SealedExportInput>({
    fn: async ({ passphrase, password }) => {
      await apiRequest<unknown>('/api/v1/auth/step-up', {
        method: 'POST',
        body: { password, action: 'manage', app: STEP_UP_SCOPE },
        fallbackMessage: 'confirm password failed',
      })
      return apiRequest<SealedExportResult>(`${BASE}/export/sealed`, {
        method: 'POST',
        body: { passphrase },
        fallbackMessage: 'sealed export failed',
      })
    },
    invalidate: [],
  })
}

export function useImportConnectionProfiles() {
  return useApiMutation<ProfileImportResult, ProfileImportInput>({
    fn: (input) =>
      apiRequest<ProfileImportResult>(`${BASE}/import`, {
        method: 'POST',
        body: input,
        fallbackMessage: 'import connection profiles failed',
      }),
    invalidate: (_vars, data) =>
      data.imported
        ? [connectionProfileKeys.all]
        : [connectionProfileKeys.trusted()],
  })
}

export function useRemoveTrustedInstance() {
  return useApiMutation<null, string>({
    fn: (keyId) =>
      apiRequest<null>(`${BASE}/trusted-instances/${enc(keyId)}`, {
        method: 'DELETE',
        fallbackMessage: 'remove trusted instance failed',
      }),
    invalidate: [connectionProfileKeys.trusted()],
  })
}

// ref: 341e6a391d43
