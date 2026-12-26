import type { NodeInventoryItem } from '@/queries/nodeInventory'

export function filterInventory(
  items: NodeInventoryItem[],
  query: string,
): NodeInventoryItem[] {
  const q = query.trim().toLowerCase()
  if (!q) return items
  return items.filter((n) =>
    [
      n.name,
      n.os_name,
      n.os_id,
      n.os_version,
      n.kernel,
      n.arch,
      n.address,
      n.mesh_address,
      n.provider,
      n.region,
      n.status,
      ...(n.interfaces?.flatMap((i) => i.addresses) ?? []),
    ].some((v) => v?.toLowerCase().includes(q)),
  )
}

// Raw values and stable English headers, matching the server's CSV.
export function inventoryRows(items: NodeInventoryItem[]): string[][] {
  const header = [
    'name',
    'status',
    'address',
    'mesh_address',
    'provider',
    'region',
    'os',
    'kernel',
    'arch',
    'cpu_cores',
    'memory_bytes',
    'disk_bytes',
    'disks',
    'docker_version',
    'os_support',
    'os_support_until',
    'interfaces',
    'boot_time',
  ]
  return [
    header,
    ...items.map((n) =>
      [
        n.name,
        n.status,
        n.address,
        n.mesh_address,
        n.provider,
        n.region,
        n.os_name || n.os_id,
        n.kernel,
        n.arch,
        n.cpu_cores,
        n.memory_total_bytes,
        n.disk_total_bytes,
        n.disks?.join(' '),
        n.docker_version,
        n.os_support,
        n.os_support_until,
        n.interfaces
          ?.map((i) => `${i.name}=${i.addresses.join(' ')}`)
          .join('; '),
        n.boot_unix_seconds
          ? new Date(n.boot_unix_seconds * 1000)
              .toISOString()
              .replace('.000Z', 'Z')
          : '',
      ].map((v) => String(v ?? '')),
    ),
  ]
}

// ref: ef418c5d71a4
