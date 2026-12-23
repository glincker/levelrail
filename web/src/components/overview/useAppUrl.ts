import { useQuery } from '@tanstack/react-query'
import { useAppNetwork } from '../../queries/appNetwork'
import {
  ingressSettingsQueryOptions,
  type IngressSettings,
} from '../../queries/domains'
import type { AppDetail } from '../../types/appDetail'

type LinkPorts = Pick<
  IngressSettings,
  'public_https_port' | 'tls_terminated_upstream' | 'ingress_https_port'
>

/** https URL of a domain, with the port the server puts in its own links. */
export function domainUrl(domain: string, ingress?: LinkPorts): string {
  const port =
    ingress?.public_https_port ||
    (ingress?.tls_terminated_upstream ? 443 : ingress?.ingress_https_port)
  return port && port !== 443
    ? `https://${domain}:${port}`
    : `https://${domain}`
}

export function useDomainUrl(enabled = true): (domain: string) => string {
  const { data } = useQuery({ ...ingressSettingsQueryOptions(), enabled })
  return (domain) => domainUrl(domain, data)
}

/** Public URL of the app: primary domain, then the fallback URL, then the host port. */
export function appUrlFrom(
  app: Pick<AppDetail, 'domains'>,
  network?: { running: boolean; host_port?: number; fallback_url?: string },
  hostname = window.location.hostname,
  ingress?: LinkPorts,
): string | null {
  const domain = app.domains?.[0]
  if (domain) return domainUrl(domain, ingress)
  if (network?.fallback_url) return network.fallback_url
  if (network?.running && network.host_port) {
    return `http://${hostname}:${network.host_port}`
  }
  return null
}

export function useAppUrl(app: AppDetail): string | null {
  const { data: network } = useAppNetwork(app.name)
  const { data: ingress } = useQuery({
    ...ingressSettingsQueryOptions(),
    enabled: Boolean(app.domains?.length),
  })
  return appUrlFrom(app, network, undefined, ingress)
}
