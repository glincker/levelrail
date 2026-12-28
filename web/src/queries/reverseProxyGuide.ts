// GET /api/v1/system/reverse-proxy (internal/api/reverse_proxy_guide.go).
import { useMutation } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface ReverseProxyHolder {
  port: number
  container: string
  image: string
  kind?: string
}

export interface ReverseProxyPlan {
  domain: string
  proxy: string
  upstream_url: string
  needs_rebind: boolean
  rebind?: string
  snippet: string
  snippet_path?: string
  steps: string[]
}

export interface ReverseProxyGuide {
  holders: ReverseProxyHolder[]
  detected_proxy?: string
  plan?: ReverseProxyPlan
  check?: { resolves_to_host: boolean; reachable: boolean; detail?: string }
}

export interface ReverseProxyRequest {
  domain: string
  proxy?: string
  verify?: boolean
}

export async function fetchReverseProxyGuide(
  req: Partial<ReverseProxyRequest>,
): Promise<ReverseProxyGuide> {
  const q = new URLSearchParams()
  if (req.domain) q.set('domain', req.domain)
  if (req.proxy) q.set('proxy', req.proxy)
  if (req.verify) q.set('verify', 'true')
  const qs = q.toString()
  return apiRequest<ReverseProxyGuide>(
    `/api/v1/system/reverse-proxy${qs ? `?${qs}` : ''}`,
    { fallbackMessage: 'reverse proxy guide failed' },
  )
}

export function useReverseProxyGuide() {
  return useMutation<ReverseProxyGuide, ApiError, ReverseProxyRequest>({
    mutationFn: (req) => fetchReverseProxyGuide(req),
  })
}
