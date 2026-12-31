import { useQueries, useQuery } from '@tanstack/react-query'
import { asList } from '../../../lib/utils'
import { dnsRecordsQueryOptions } from '../../../queries/cloudflareDnsEditor'
import { useTunnels } from '../../../queries/cloudflareTunnels'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { domainsQueryOptions } from '../../../queries/domains'
import { mappableDomains, mapState, type MappedDomain } from './domainMapModel'

// Records are read only for zones that hold at least one app domain.
export function useDomainMap() {
  const zonesQ = useCloudflareZones(true)
  const domainsQ = useQuery(domainsQueryOptions())
  const tunnelsQ = useTunnels()
  const zones = asList(zonesQ.data?.zones)
  const matched = mappableDomains(asList(domainsQ.data), zones)
  const zoneIds = [...new Set(matched.map((m) => m.zone.id))]
  const records = useQueries({
    queries: zoneIds.map((id) => dnsRecordsQueryOptions(id)),
  })
  const tunnels = asList(tunnelsQ.data?.tunnels)
  const rows: MappedDomain[] = matched.map(({ domain, zone }) => {
    const items = records[zoneIds.indexOf(zone.id)]?.data?.items
    return {
      domain: domain.domain,
      service: domain.service_name,
      kind: domain.kind,
      zoneId: zone.id,
      zoneName: zone.name,
      ...mapState(domain.domain, items, tunnels),
    }
  })
  return {
    rows,
    zones,
    tunnels,
    isPending:
      zonesQ.isPending ||
      domainsQ.isPending ||
      records.some((r) => r.isPending),
    isError: zonesQ.isError || domainsQ.isError,
    error: zonesQ.error ?? domainsQ.error,
    refetch: () => {
      void zonesQ.refetch()
      void domainsQ.refetch()
    },
  }
}

// ref: 475a53c4f9a0
