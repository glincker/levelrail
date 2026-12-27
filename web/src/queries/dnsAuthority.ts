import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

// Mirrors dnszones.Authority.
export interface DnsAuthority {
  domain: string
  name_servers: { name: string; provider: string }[] | null
  providers: string[] | null
  proxied: boolean
  points_here: boolean
  // Nanoseconds, absent when the resolver does not expose it.
  ttl?: number
  risks: string[] | null
}

async function fetchDnsAuthority(domain: string): Promise<DnsAuthority> {
  const res = await fetch(
    `/api/v1/dns/authority?domain=${encodeURIComponent(domain)}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `dns authority failed: ${res.status}`),
    )
  }
  return (await res.json()) as DnsAuthority
}

export function useDnsAuthority(domain: string) {
  return useQuery({
    queryKey: ['dns-authority', domain],
    queryFn: () => fetchDnsAuthority(domain),
    staleTime: 60_000,
    retry: false,
  })
}

// ref: 8fa7fe24f3f5
