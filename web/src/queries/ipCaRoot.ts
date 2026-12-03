// GET /api/v1/settings/ingress/ca-root (internal/api/ingress_ca_root.go), root only.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface IpCaRoot {
  certificate: string
  sha256_fingerprint: string
  subject: string
  not_after: string
}

export async function fetchIpCaRoot(): Promise<IpCaRoot> {
  const res = await fetch('/api/v1/settings/ingress/ca-root')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch CA certificate failed: ${res.status}`),
    )
  }
  return (await res.json()) as IpCaRoot
}

export function useIpCaRoot(enabled: boolean) {
  return useQuery<IpCaRoot, ApiError>({
    queryKey: ['ingress-ip-ca-root'],
    queryFn: fetchIpCaRoot,
    enabled,
    retry: false,
    staleTime: 0,
  })
}

// ref: 99805681508c
