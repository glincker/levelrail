import { describe, expect, it } from 'vitest'
import { cliSteps } from './firewallState'
import { isDatabasePort, rulePresets } from './rulePresets'

describe('cliSteps', () => {
  it('groups the doctor fix for every tool', () => {
    const fix =
      '(ufw) ufw allow 80/tcp; (nftables) nft add rule x; (ufw) ufw allow 443/tcp'
    expect(cliSteps(undefined, fix)).toEqual([
      { label: 'ufw', command: 'ufw allow 80/tcp\nufw allow 443/tcp' },
      { label: 'nftables', command: 'nft add rule x' },
    ])
  })

  it('leaves prose advice out of the commands', () => {
    expect(cliSteps(undefined, 'allow SSH with iptables')).toEqual([])
  })
})

describe('rulePresets', () => {
  it('marks a detected database port as one', () => {
    const presets = rulePresets([
      {
        key: 'k',
        local: true,
        host: {
          port: 8123,
          protocol: 'tcp',
          app: 'events',
          bind_address: '0.0.0.0',
          allowed: false,
        },
      },
    ])
    expect(presets.find((p) => p.port === 8123)?.published).toBe(true)
    expect(isDatabasePort(5432, presets)).toBe(true)
    expect(isDatabasePort(443, presets)).toBe(false)
  })
})
