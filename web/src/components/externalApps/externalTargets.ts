import type { ExternalApp } from '../../queries/externalApps'
import type { StandaloneDomain } from '../../queries/standaloneDomains'
import { domainUrl } from '../overview/useAppUrl'

export interface ExternalPort {
  /** Standalone domain target, container:NAME:PORT. */
  target: string
  container: string
  containerPort: number
  hostPort: number
}

/** The TCP ports a domain or a link can reach, published ones first. */
export function externalPorts(app: ExternalApp): ExternalPort[] {
  const out = new Map<string, ExternalPort>()
  for (const c of app.containers ?? []) {
    for (const p of c.ports ?? []) {
      if (p.protocol !== 'tcp') continue
      const target = `container:${c.name}:${p.container_port}`
      if (out.get(target)?.hostPort) continue
      out.set(target, {
        target,
        container: c.name,
        containerPort: p.container_port,
        hostPort: p.host_port,
      })
    }
  }
  return [...out.values()].sort(
    (a, b) => Number(b.hostPort > 0) - Number(a.hostPort > 0),
  )
}

export function externalDomains(
  app: ExternalApp,
  domains: StandaloneDomain[],
): StandaloneDomain[] {
  const names = (app.containers ?? []).map((c) => `container:${c.name}:`)
  return domains.filter((d) => names.some((n) => d.target.startsWith(n)))
}

/** Where to open the app: its domain, else its first published port. */
export function externalUrl(
  app: ExternalApp,
  domains: StandaloneDomain[],
  hostname: string,
  toUrl: (domain: string) => string = domainUrl,
): string | undefined {
  const [domain] = externalDomains(app, domains)
  if (domain) return toUrl(domain.domain)
  const port = externalPorts(app).find((p) => p.hostPort > 0)
  return port ? `http://${hostname}:${port.hostPort}` : undefined
}
