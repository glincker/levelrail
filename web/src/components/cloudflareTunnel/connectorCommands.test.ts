import { describe, expect, it } from 'vitest'
import {
  defaultPlatform,
  extractTunnelToken,
  runCommand,
} from './connectorCommands'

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

  it('preselects the NAS when the server is one', () => {
    expect(defaultPlatform(true, 'mac')).toBe('nas')
    expect(defaultPlatform(false, 'mac')).toBe('macos')
    expect(defaultPlatform(undefined, 'unknown')).toBe('apt')
  })

  it('runs the connector as a container on a NAS', () => {
    expect(runCommand('nas', 'x')).toMatch(/^sudo docker run .* --token x$/)
    expect(runCommand('arm', 'x')).toBe('sudo cloudflared service install x')
  })
})
