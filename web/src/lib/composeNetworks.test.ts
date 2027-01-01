import { describe, expect, it } from 'vitest'
import { declareNetwork, undeclaredNetworks } from './composeNetworks'

describe('undeclaredNetworks', () => {
  it('reads the name from the refusal and from the ignored notice once', () => {
    expect(
      undeclaredNetworks([
        'service "web": networks.back.end: the network is not declared under the top level networks, declare it with:',
        'network "back.end" is not declared under the top level networks and is ignored',
        'networks.lan.ipam.config.subnet: overlaps networks.wan',
      ]),
    ).toEqual(['back.end'])
  })
})

describe('declareNetwork', () => {
  it.each([
    ['services: {}', 'services: {}\nnetworks:\n  lan: {}\n'],
    ['networks:\n    wan: {}\n', 'networks:\n    lan: {}\n    wan: {}\n'],
    ['networks: {}\n', 'networks:\n  lan: {}\n'],
  ])('declares the network in %j', (yaml, want) => {
    expect(declareNetwork(yaml, 'lan')).toBe(want)
  })

  it('leaves a filled flow mapping alone', () => {
    expect(declareNetwork('networks: {wan: {}}\n', 'lan')).toBeNull()
  })
})
