import { domainUrl } from '../components/overview/useAppUrl'
import type { AppListEntry } from '../types/appDetail'
import type { AppNetwork } from '../queries/appNetwork'
import type { AppUrls } from '../queries/appUrls'
import { urlHost } from './urlReachability'

export const APP_POLL_INTERVAL_MS = 3_000
export const APP_POLL_BUDGET_MS = 10 * 60_000
export const APP_SLOW_AFTER_MS = 2 * 60_000

/** SAMPLE_TEMPLATE_ID is the small stateless catalog template the onboarding one-click deploy installs. */
export const SAMPLE_TEMPLATE_ID = 'nginx'

/** SAMPLE_APP is the one-click first deploy: small, public, and serves 200 on /. */
export const SAMPLE_APP = {
  name: 'sample-app',
  image: 'nginx:alpine',
  port: 80,
  readinessPath: '/',
} as const

/** pollInterval returns intervalMs while polling should continue, false once done or past maxMs since startedAt. */
export function pollInterval(
  done: boolean,
  startedAt: number,
  now: number,
  intervalMs: number,
  maxMs: number,
): number | false {
  if (done) return false
  if (now - startedAt >= maxMs) return false
  return intervalMs
}

export type AppPhase = 'none' | 'deploying' | 'slow' | 'live' | 'failed'

/** pickTrackedApp prefers the sample app, else the first app. */
export function pickTrackedApp(
  apps: AppListEntry[],
  preferredName: string,
): AppListEntry | undefined {
  return apps.find((a) => a.name === preferredName) ?? apps[0]
}

/** firstAppPhase maps an app's status summary plus elapsed time onto deploy phases. */
export function firstAppPhase(
  app: AppListEntry | undefined,
  trackingSince: number,
  now: number,
  slowAfterMs: number,
): AppPhase {
  if (!app) return 'none'
  if (app.status.variant === 'success') return 'live'
  if (app.status.variant === 'destructive') return 'failed'
  return now - trackingSince >= slowAfterMs ? 'slow' : 'deploying'
}

/** liveUrl picks the best address to open a live app at. */
export function liveUrl(
  app: AppListEntry,
  network: AppNetwork | undefined,
  hostname: string,
  toUrl: (domain: string) => string = domainUrl,
): string | undefined {
  const [domain] = app.domains ?? []
  if (domain) return toUrl(domain)
  if (network?.fallback_url) return network.fallback_url
  const loopbackOnly = app.bind_address === 'private' || app.bind_address === ''
  const browserOnHost = hostname === 'localhost' || hostname === '127.0.0.1'
  if (network?.host_port && (!loopbackOnly || browserOnHost)) {
    return `http://${hostname}:${network.host_port}`
  }
  return undefined
}

/** directUrl is the plain IP:port address the API reports as reachable, public ones first. */
export function directUrl(urls: AppUrls | undefined): string | undefined {
  const open = (urls?.addresses ?? []).filter(
    (a) => a.url && a.reachable_hint === 'reachable',
  )
  return (
    open.find((a) => a.kind === 'public')?.url ??
    open.find((a) => a.kind === 'lan')?.url
  )
}

export type AddressKind = 'domain' | 'direct' | 'http' | 'fallback' | 'host'

export interface FirstAppAddress {
  url: string
  kind: AddressKind
  /** True when the https name is opened before its certificate exists. */
  certWarning: boolean
}

/** firstAppAddress picks one openable address: domain, direct, plain-http route, then the https name. */
export function firstAppAddress(
  app: AppListEntry,
  network: AppNetwork | undefined,
  urls: AppUrls | undefined,
  hostname: string,
  httpsIssued: boolean,
  toUrl: (domain: string) => string = domainUrl,
): FirstAppAddress | undefined {
  const [domain] = app.domains ?? []
  if (domain) {
    return { url: toUrl(domain), kind: 'domain', certWarning: false }
  }
  if (httpsIssued && network?.fallback_url) {
    return { url: network.fallback_url, kind: 'fallback', certWarning: false }
  }
  // Of several LAN addresses, only the one this browser already uses is known to work.
  const lan = (urls?.addresses ?? []).find(
    (a) =>
      a.kind === 'lan' &&
      a.reachable_hint === 'reachable' &&
      a.url &&
      urlHost(a.url) === hostname,
  )?.url
  const direct = lan ?? directUrl(urls)
  if (direct) return { url: direct, kind: 'direct', certWarning: false }
  if (urls?.http_fallback_url) {
    return { url: urls.http_fallback_url, kind: 'http', certWarning: false }
  }
  if (network?.fallback_url) {
    return { url: network.fallback_url, kind: 'fallback', certWarning: true }
  }
  const url = liveUrl(app, network, hostname)
  return url ? { url, kind: 'host', certWarning: false } : undefined
}
