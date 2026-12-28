import { getJSON, ensureOk, sendJSON } from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export interface DomainFirewallFix {
  domain: string
  applied: boolean
  status: 'no_cloud_server' | 'no_firewall' | 'already_open' | 'missing'
  provider?: string
  server_name?: string
  firewall_id?: string
  firewall_name?: string
  shared_with?: number
  missing_ports: number[]
  unread?: string[]
}

const path = (domain: string) =>
  `/api/v1/domains/${encodeURIComponent(domain)}/firewall-fix`

/** Reads the cloud accounts live, so it runs only when asked. */
export function useFirewallPlan() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (domain: string) =>
      getJSON<DomainFirewallFix>(path(domain), 'read the cloud firewall'),
    invalidate: [],
  })
}

export function useApplyFirewallFix() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (seen: DomainFirewallFix) => {
      await ensureOk(
        await sendJSON(path(seen.domain), 'POST', {
          confirm: seen.domain,
          firewall_id: seen.firewall_id,
          missing_ports: seen.missing_ports,
          shared_with: seen.shared_with ?? 0,
        }),
        'open the ports',
      )
    },
    invalidate: ({ domain }) => [['https-check', domain]],
  })
}

// ref: e764c8061ec9
