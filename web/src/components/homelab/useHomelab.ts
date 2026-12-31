import { useQueries, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'
import { useBackupCoverage } from '../../queries/backupCoverage'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { nasKeys, useNasHosts, type NasHealth } from '../../queries/nas'
import { useNetworkDevices } from '../../queries/networkDevices'
import { networkShareListQueryOptions } from '../../queries/networkShares'
import { nodeListQueryOptions } from '../../queries/nodes'
import { knownHosts } from '../nas/nasModel'
import type { NasUnit } from './homelabModel'

export function useHomelab() {
  const nodes = useQuery({ ...nodeListQueryOptions(), retry: false })
  const usage = useFleetResourceUsage()
  const monitored = useNasHosts()
  const shares = useQuery(networkShareListQueryOptions())
  const targets = useQuery(backupTargetListQueryOptions())
  const coverage = useBackupCoverage()
  const devices = useNetworkDevices()

  const hosts = knownHosts(monitored.data ?? [], shares.data ?? [])
  const isMonitored = (host: string) =>
    (monitored.data ?? []).some((h) => h.host.trim().toLowerCase() === host)
  // No polling: every read is live and can wake sleeping disks.
  const health = useQueries({
    queries: hosts.map((host) => ({
      queryKey: nasKeys.health(host),
      queryFn: ({ signal }) =>
        apiRequest<NasHealth>(
          `/api/v1/nas/snmp/health?host=${encodeURIComponent(host)}`,
          { fallbackMessage: 'nas health', signal },
        ),
      enabled: isMonitored(host),
      retry: false,
      refetchOnWindowFocus: false,
    })),
  })
  const nas: NasUnit[] = hosts.map((host, i) => ({
    host,
    monitored: isMonitored(host),
    health: health[i]?.data,
    failed: health[i]?.isError ?? false,
  }))

  return {
    nodes,
    usage: usage.data,
    nas,
    monitored,
    shares,
    targets,
    coverage,
    devices,
    loading:
      nodes.isPending ||
      monitored.isPending ||
      shares.isPending ||
      devices.isPending ||
      health.some((q, i) => q.isPending && isMonitored(hosts[i] ?? '')),
    failed:
      nodes.isError ||
      monitored.isError ||
      shares.isError ||
      devices.isError ||
      coverage.isError,
  }
}

// ref: e9234cb52b03
