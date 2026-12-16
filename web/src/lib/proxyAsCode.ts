import type {
  ProxyIntegration,
  ProxySettings,
} from '../queries/proxyIntegration'

const OPTIONAL_KEYS = [
  'dynamic_dir',
  'entrypoint_http',
  'entrypoint_https',
  'cert_resolver',
  'upstream_host',
  'container',
  'cert_dir',
  'webroot',
] as const

function providerOf(s: ProxySettings): string {
  if (s.integration === 'traefik_file') return 'traefik'
  if (s.integration === 'nginx_file') return 'nginx'
  return 'off'
}

// Same document the CLI and the export endpoint produce; JSON strings are valid YAML scalars.
export function proxyAsCodeYaml(s: ProxySettings): string {
  const lines = [
    'version: 1',
    'kind: ProxyIntegration',
    'metadata:',
    '  name: default',
    'spec:',
    `  provider: ${providerOf(s)}`,
  ]
  for (const key of OPTIONAL_KEYS) {
    const value = s[key]
    if (value) lines.push(`  ${key}: ${JSON.stringify(value)}`)
  }
  return `${lines.join('\n')}\n`
}

// Files only, never content: a managed file that is missing or differs from what would be written now.
export function proxyDriftFiles(data: ProxyIntegration): string[] {
  if (data.settings.integration === 'off') return []
  return data.domains
    .filter((d) => d.state === 'stale' || d.state === 'missing')
    .map((d) => d.file)
    .sort()
}

// ref: 1214328ab050
