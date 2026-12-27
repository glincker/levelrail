import { describe, expect, it } from 'vitest'
import type { NetworkRegister } from '@/queries/networkRegister'
import { filterRegister, registerCsv } from './NetworkRegisterData'

const reg: NetworkRegister = {
  addresses: [
    {
      address: '10.0.0.2',
      scope: 'private',
      sources: ['server'],
      owners: ['web1'],
      conflict: false,
    },
  ],
  ports: [
    {
      server: 'web1',
      port: 8080,
      protocol: 'tcp',
      app: '=api',
      container_port: 80,
      conflict: true,
    },
  ],
}

describe('network register data', () => {
  it('filters addresses and ports together', () => {
    expect(filterRegister(reg, '8080').addresses).toHaveLength(0)
    expect(filterRegister(reg, 'web1').ports).toHaveLength(1)
  })

  it('keeps only conflicts when asked', () => {
    const only = filterRegister(reg, '', true)
    expect(only.addresses).toHaveLength(0)
    expect(only.ports).toHaveLength(1)
  })

  it('neutralizes spreadsheet formulas in the export', () => {
    expect(registerCsv(reg)).toContain("'=api")
  })
})
