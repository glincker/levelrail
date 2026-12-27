import { toCsv } from '@/lib/csvExport'
import type { NetworkRegister } from '@/queries/networkRegister'

export function filterRegister(
  reg: NetworkRegister,
  query: string,
  conflictsOnly = false,
): NetworkRegister {
  const q = query.trim().toLowerCase()
  const has = (values: string[]) =>
    !q || values.some((v) => v.toLowerCase().includes(q))
  // Conflicts first; the sort is stable, so the server order holds otherwise.
  const pick = <T extends { conflict: boolean }>(
    rows: T[],
    match: (row: T) => boolean,
  ) =>
    rows
      .filter((r) => (!conflictsOnly || r.conflict) && match(r))
      .sort((a, b) => Number(b.conflict) - Number(a.conflict))
  return {
    addresses: pick(reg.addresses, (a) => has([a.address, ...a.owners])),
    ports: pick(reg.ports, (p) => has([p.server, p.app, String(p.port)])),
  }
}

export function registerCsv(reg: NetworkRegister): string {
  return toCsv([
    [
      'kind',
      'address_or_server',
      'port',
      'protocol',
      'scope',
      'sources',
      'owners_or_app',
      'conflict',
    ],
    ...reg.addresses.map((a) => [
      'address',
      a.address,
      '',
      '',
      a.scope,
      a.sources.join(' '),
      a.owners.join('; '),
      String(a.conflict),
    ]),
    ...reg.ports.map((p) => [
      'port',
      p.server,
      String(p.port),
      p.protocol,
      '',
      '',
      p.app,
      String(p.conflict),
    ]),
  ])
}

// ref: 12631dec39f2
