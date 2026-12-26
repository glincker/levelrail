import { describe, expect, it } from 'vitest'
import type { NodeInventoryItem } from '@/queries/nodeInventory'
import { filterInventory, inventoryRows } from './NodeInventoryData'

const node = (over: Partial<NodeInventoryItem>): NodeInventoryItem => ({
  node_id: over.name ?? 'n',
  name: 'n',
  status: 'online',
  reported: true,
  os_support: 'unknown',
  ...over,
})

describe('node inventory data', () => {
  const items = [
    node({ name: 'web1', os_name: 'Ubuntu 22.04', address: '10.0.0.2' }),
    node({ name: 'db1', os_name: 'Debian 12', cpu_cores: 8 }),
  ]

  it('filters across name, OS and address', () => {
    expect(filterInventory(items, 'debian').map((n) => n.name)).toEqual(['db1'])
    expect(filterInventory(items, '10.0.0').map((n) => n.name)).toEqual([
      'web1',
    ])
  })

  it('finds and exports interface addresses', () => {
    const withIface = node({
      name: 'nas',
      boot_unix_seconds: 1700000000,
      interfaces: [{ name: 'eth0', addresses: ['192.168.1.9'] }],
    })
    expect(filterInventory([...items, withIface], '192.168')).toHaveLength(1)
    expect(inventoryRows([withIface])[1]?.slice(16)).toEqual([
      'eth0=192.168.1.9',
      '2023-11-14T22:13:20Z',
    ])
  })

  it('exports one row per server with blanks for unreported facts', () => {
    const rows = inventoryRows(items)
    expect(rows).toHaveLength(3)
    expect(rows[2]?.[9]).toBe('8')
    expect(rows[1]?.[9]).toBe('')
  })
})
