// The five choices, used while the server has not reported its own list.
import type { ProxyProvider } from '../../queries/proxyIntegration'

export const FALLBACK_PROVIDERS: ProxyProvider[] = [
  { kind: 'embedded', mode: 'builtin', detected: false, selected: true },
  { kind: 'traefik', mode: 'managed', detected: false, selected: false },
  { kind: 'nginx', mode: 'managed', detected: false, selected: false },
  { kind: 'caddy', mode: 'manual', detected: false, selected: false },
  { kind: 'haproxy', mode: 'manual', detected: false, selected: false },
]

// ref: 347d552acab8
