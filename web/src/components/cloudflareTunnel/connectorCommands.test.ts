import { describe, expect, it } from 'vitest'
import { extractTunnelToken, lanServiceUrl } from './connectorCommands'

// Built at run time so no token-shaped literal sits in the repo.
const TOKEN = btoa(JSON.stringify({ a: 'acct', t: 'tun', s: 'sec' }))

describe('connectorCommands', () => {
  it('takes the token out of a pasted install command', () => {
    expect(
      extractTunnelToken(`sudo cloudflared service install '${TOKEN}'`),
    ).toBe(TOKEN)
    expect(extractTunnelToken(TOKEN)).toBe(TOKEN)
    expect(extractTunnelToken('tok')).toBe('tok')
  })

  it('suggests a LAN service URL only for a private address', () => {
    const at = (hostname: string) =>
      lanServiceUrl({ hostname, port: '8080', protocol: 'http:' })
    expect(at('192.168.1.20')).toBe('http://192.168.1.20:8080')
    expect(at('nas.example.com')).toBeUndefined()
  })
})
