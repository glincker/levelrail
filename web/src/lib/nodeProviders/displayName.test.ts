import { describe, expect, it } from 'vitest'
import { providerDisplayName } from './displayName'

describe('providerDisplayName', () => {
  it('uses the brand table when the name is the lowercase id', () => {
    expect(providerDisplayName({ id: 'alibaba', name: 'alibaba' })).toBe(
      'Alibaba Cloud',
    )
    expect(providerDisplayName({ provider: 'tencent' })).toBe('Tencent Cloud')
    expect(providerDisplayName({ id: 'fakecloud' })).toBe('Fake cloud')
  })
  it('keeps a real server name', () => {
    expect(providerDisplayName({ id: 'alibaba', name: 'Alibaba Cloud' })).toBe(
      'Alibaba Cloud',
    )
    expect(providerDisplayName({ id: 'x', name: 'Acme Cloud' })).toBe(
      'Acme Cloud',
    )
  })
  it('title cases unknown ids', () => {
    expect(providerDisplayName({ id: 'some-new_cloud' })).toBe('Some New Cloud')
  })
})
