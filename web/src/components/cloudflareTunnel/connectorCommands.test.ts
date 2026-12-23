import { describe, expect, it } from 'vitest'
import { extractTunnelToken } from './connectorCommands'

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
})
