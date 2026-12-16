import { describe, expect, it } from 'vitest'
import { proxyAsCodeYaml, proxyDriftFiles } from './proxyAsCode'
import type {
  ProxyIntegration,
  ProxySettings,
} from '../queries/proxyIntegration'

const settings: ProxySettings = {
  integration: 'nginx_file',
  dynamic_dir: '/etc/nginx/lr',
  entrypoint_http: '',
  entrypoint_https: '',
  cert_resolver: '',
  upstream_host: 'host.docker.internal',
  container: 'proxy',
  cert_dir: '/certs',
}

describe('proxyAsCode', () => {
  it('renders the nginx settings as a document without empty keys', () => {
    const yaml = proxyAsCodeYaml(settings)
    expect(yaml).toContain('kind: ProxyIntegration')
    expect(yaml).toContain('provider: nginx')
    expect(yaml).toContain('container: "proxy"')
    expect(yaml).not.toContain('entrypoint_http')
  })

  it('names drifted files only while the integration is on', () => {
    const data = {
      settings,
      domains: [
        { file: 'b.conf', state: 'stale' },
        { file: 'a.conf', state: 'missing' },
        { file: 'c.conf', state: 'written' },
      ],
    } as unknown as ProxyIntegration
    expect(proxyDriftFiles(data)).toEqual(['a.conf', 'b.conf'])
    const off = {
      ...data,
      settings: { ...settings, integration: 'off' },
    } as ProxyIntegration
    expect(proxyDriftFiles(off)).toEqual([])
  })
})
