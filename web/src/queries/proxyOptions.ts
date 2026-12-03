// GET /api/v1/system/proxy-options (internal/api/proxy_options.go). Read only.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { ReverseProxyHolder, ReverseProxyPlan } from './reverseProxyGuide'

export type ProxyChoiceKind = 'builtin' | 'nginx' | 'traefik' | 'caddy'

export interface ProxyChoice {
  kind: ProxyChoiceKind
  title: string
  recommended: boolean
  selected: boolean
  detected: boolean
  https: string
  deploys: string
  restart_required: boolean
}

export interface ProxyChoiceSwitch {
  use: ProxyChoiceKind
  restart_required: boolean
  commands: { run: string; why: string }[]
  notes: string[]
  plan?: ReverseProxyPlan
}

export interface ProxyChoices {
  detected_proxy: string
  holders: ReverseProxyHolder[]
  current: string
  options: ProxyChoice[]
  switch?: ProxyChoiceSwitch
}

export async function fetchProxyChoices(
  use: ProxyChoiceKind,
  domain: string,
): Promise<ProxyChoices> {
  const q = new URLSearchParams({ use })
  if (domain) q.set('domain', domain)
  const res = await fetch(`/api/v1/system/proxy-options?${q.toString()}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch proxy options failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProxyChoices
}

export function useProxyChoices(use: ProxyChoiceKind, domain: string) {
  return useQuery<ProxyChoices, ApiError>({
    queryKey: ['proxy-options', use, domain],
    queryFn: () => fetchProxyChoices(use, domain),
    // Keeps the choice list on screen while the next choice loads.
    placeholderData: (previous) => previous,
    retry: false,
    staleTime: 30_000,
  })
}

// ref: e9e52c1de204
