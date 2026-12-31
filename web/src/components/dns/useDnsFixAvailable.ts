import { useQuery } from '@tanstack/react-query'
import { useAbilities } from '../../hooks/useAbilities'
import { detectDnsProvider } from '../../queries/domainDns'
import { domainDnsFixKeys, planDnsFix } from '../../queries/domainDnsFix'

/** The record planner's refusal when no account can write records, whatever detection says. */
export const NO_DNS_PROVIDER = /no dns provider is connected/i

/** True when a plan exists but no connected account can write the record. */
export function useDnsFixNoProvider(app: string, domain: string): boolean {
  const enabled = useDnsFixAvailable(app, domain)
  const plan = useQuery({
    queryKey: domainDnsFixKeys.plan(app, domain),
    queryFn: () => planDnsFix(app, domain),
    enabled,
    retry: false,
  }).data
  return (
    enabled &&
    plan?.method === 'none' &&
    NO_DNS_PROVIDER.test(plan.message ?? '')
  )
}

/** True when a connected account holds the zone and the caller may write it. */
export function useDnsFixAvailable(app: string, domain: string): boolean {
  const { can } = useAbilities()
  // Same key as the DNS wizard, so connecting an account refreshes both.
  const det = useQuery({
    queryKey: ['dns-setup', 'detect', domain],
    queryFn: ({ signal }) => detectDnsProvider(domain, signal),
    enabled: !!app && !!domain,
    staleTime: 60_000,
    retry: false,
  }).data
  return !!app && can('root') && det?.connected === true
}

// ref: 702f489c2c7d
