// /api/v1/apps/{name}/domains/{domain}/key-gate and /api-keys
// (internal/api/domain_api_keys.go). A key's plaintext comes back once.

import { useQuery } from '@tanstack/react-query'
import type { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface DomainKeyGate {
  enabled: boolean
  header_name: string
  active_keys: number
  pending?: boolean
}

export interface DomainApiKey {
  id: string
  name: string
  key_prefix: string
  status: 'active' | 'rotating' | 'expired' | 'revoked'
  last_used_at?: string
}

export interface CreatedDomainApiKey extends DomainApiKey {
  api_key: string
}

export interface NewDomainApiKey {
  name: string
  rpm?: number
  daily_quota?: number
  expires_at?: string
}

export interface DomainApiKeyUsageDay {
  day: string
  allowed: number
  limited: number
}

function domainPath(appName: string, domain: string): string {
  return `/api/v1/apps/${encodeURIComponent(appName)}/domains/${encodeURIComponent(domain)}`
}

function keysOf(appName: string, domain: string) {
  return ['apps', appName, 'domains', domain] as const
}

export function useDomainKeyGate(appName: string, domain: string) {
  return useQuery({
    queryKey: [...keysOf(appName, domain), 'key-gate'],
    queryFn: ({ signal }) =>
      apiRequest<DomainKeyGate>(`${domainPath(appName, domain)}/key-gate`, {
        fallbackMessage: 'fetch API key setting failed',
        signal,
      }),
    enabled: domain.length > 0,
    staleTime: 30_000,
  })
}

export function useDomainApiKeys(appName: string, domain: string) {
  return useQuery({
    queryKey: [...keysOf(appName, domain), 'api-keys'],
    queryFn: ({ signal }) =>
      apiRequest<DomainApiKey[]>(`${domainPath(appName, domain)}/api-keys`, {
        fallbackMessage: 'fetch API keys failed',
        signal,
      }),
  })
}

export function useDomainApiKeyUsage(
  appName: string,
  domain: string,
  id: string,
) {
  return useQuery({
    queryKey: [...keysOf(appName, domain), 'api-keys', id, 'usage'],
    queryFn: ({ signal }) =>
      apiRequest<DomainApiKeyUsageDay[]>(
        `${domainPath(appName, domain)}/api-keys/${encodeURIComponent(id)}/usage?days=14`,
        { fallbackMessage: 'fetch API key usage failed', signal },
      ),
  })
}

function invalidated(appName: string, domain: string) {
  return [
    [...keysOf(appName, domain), 'key-gate'],
    [...keysOf(appName, domain), 'api-keys'],
  ]
}

export function useSetDomainKeyGate(appName: string, domain: string) {
  return useApiMutation<
    DomainKeyGate,
    { enabled: boolean; header_name: string; confirm?: boolean },
    ApiError
  >({
    fn: (body) =>
      apiRequest<DomainKeyGate>(`${domainPath(appName, domain)}/key-gate`, {
        method: 'PUT',
        body,
        fallbackMessage: 'save API key setting failed',
      }),
    invalidate: invalidated(appName, domain),
  })
}

export function useCreateDomainApiKey(appName: string, domain: string) {
  return useApiMutation<CreatedDomainApiKey, NewDomainApiKey, ApiError>({
    fn: (body) =>
      apiRequest<CreatedDomainApiKey>(
        `${domainPath(appName, domain)}/api-keys`,
        { method: 'POST', body, fallbackMessage: 'create API key failed' },
      ),
    invalidate: invalidated(appName, domain),
    // The response holds the plaintext key, so it is not kept in the cache.
    gcTime: 0,
  })
}

export function useRotateDomainApiKey(appName: string, domain: string) {
  return useApiMutation<CreatedDomainApiKey, string, ApiError>({
    fn: (id) =>
      apiRequest<CreatedDomainApiKey>(
        `${domainPath(appName, domain)}/api-keys/${encodeURIComponent(id)}/rotate`,
        { method: 'POST', body: {}, fallbackMessage: 'rotate API key failed' },
      ),
    invalidate: invalidated(appName, domain),
    gcTime: 0,
  })
}

export function useRevokeDomainApiKey(appName: string, domain: string) {
  return useApiMutation<null, string, ApiError>({
    fn: (id) =>
      apiRequest<null>(
        `${domainPath(appName, domain)}/api-keys/${encodeURIComponent(id)}`,
        { method: 'DELETE', fallbackMessage: 'revoke API key failed' },
      ),
    invalidate: invalidated(appName, domain),
  })
}
