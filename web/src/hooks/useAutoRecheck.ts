import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { proxyRecheckScheduler } from '../lib/proxyRecheckScheduler'
import type { ProxyDomain } from '../queries/proxyIntegration'

// Rechecks with a growing delay while the server says a certificate is still
// expected, so the status settles without a manual click.
export function useAutoRecheck(row: ProxyDomain) {
  const queryClient = useQueryClient()
  const until = row.recheck_until ? Date.parse(row.recheck_until) : 0
  const domain = row.domain
  useEffect(() => {
    if (!until || until <= Date.now()) return undefined
    return proxyRecheckScheduler(queryClient).watch(domain, until)
  }, [queryClient, domain, until])
}
