import { describe, expect, it } from 'vitest'
import type { DomainCheckPanelData } from '../components/DomainDnsCheck'
import {
  resolveSecurity,
  type ReachAddress,
} from '../components/appAccess/reachModel'
import { dnsRecordOptions } from './dnsRecordOptions'

describe('local server hosts', () => {
  it('are never suggested as a record target', () => {
    for (const host of ['localhost', '127.0.0.1', '::1', '0.0.0.0', '::']) {
      const data = { expected_host: host } as DomainCheckPanelData
      expect(dnsRecordOptions(data)).toEqual([])
    }
  })

  it('does not call a stopped app secure', () => {
    const addr = { security: 'secure' } as ReachAddress
    expect(resolveSecurity(addr, undefined, false)).toBe('pending')
  })
})
