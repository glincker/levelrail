// Matches /api/v1/cloudflare/tokens (root only; 404 and 501 mean absent).

import { useQuery } from '@tanstack/react-query'
import { cfRequest, hasCode } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export interface TokenPolicy {
  effect: string
  permission_groups: string[]
  resources: string[]
}

export interface HubTokenInfo {
  id: string
  name: string
  status: string
  expires_at: string | null
  last_used_at: string | null
  policies: TokenPolicy[]
}

export interface ManagedToken {
  id: string
  name: string
  status: string
  expires_at: string | null
  issued_by_levelrail: boolean
}

export interface TokensList {
  hub_token: HubTokenInfo
  tokens: ManagedToken[]
}

export interface CreateTokenBody {
  name: string
  permission_groups: string[]
  resources: string[]
  ttl_days?: number
  dry_run: boolean
}

export interface TokenPlan {
  critical?: boolean
  step_up?: StepUpNeed
}

export interface CreatedToken {
  token: { id: string; value: string }
}

export const tokensKey = ['cloudflare', 'tokens'] as const
const BASE = '/api/v1/cloudflare/tokens'

export const isHubTokenInUse = (e: unknown) => hasCode(e, 'hub_token_in_use')

export function useCfTokens(enabled: boolean) {
  return useQuery({
    ...cfCache('slow'),
    queryKey: tokensKey,
    queryFn: ({ signal }) =>
      cfRequest<TokensList>(BASE, {
        signal,
        fallbackMessage: 'Could not load the tokens',
      }),
    enabled,
    retry: false,
  })
}

// Plain functions, not mutations: the secret value must never enter a cache.
export function previewToken(
  body: Omit<CreateTokenBody, 'dry_run'>,
): Promise<TokenPlan> {
  return cfRequest<TokenPlan>(BASE, {
    method: 'POST',
    body: { ...body, dry_run: true },
    fallbackMessage: 'Could not preview the token',
  })
}

export function createToken(
  body: Omit<CreateTokenBody, 'dry_run'>,
): Promise<CreatedToken> {
  return cfRequest<CreatedToken>(BASE, {
    method: 'POST',
    body: { ...body, dry_run: false },
    fallbackMessage: 'Could not create the token',
  })
}

export function useDeleteCfToken() {
  return useApiMutation<unknown, string>({
    meta: { errorToast: false },
    fn: (id) =>
      cfRequest(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not delete the token',
      }),
    invalidate: [[...tokensKey]],
  })
}

// ref: 6dd0cd197b47
