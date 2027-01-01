import { useQuery } from '@tanstack/react-query'
import { sourcesIncomplete } from '../lib/attentionIncomplete'
import { useTranslation } from 'react-i18next'
import { liveMs } from '../lib/pollTier'
import { useNow } from '../hooks/useNow'
import { buildAttentionItems, coverDisk, dropCovered } from '../lib/attention'
import { useSnoozed } from '../components/shell/snoozeStore'
import { buildWaitingItems, rankAttentionItems } from '../lib/attentionWaiting'
import { useEnvironmentScope } from '../lib/environmentScope'
import { useDeviceActivity, useLiveDeviceAuthRequests } from './deviceAuth'
import { attentionFeedQueryOptions } from './attentionFeed'
import { deployApprovalListQueryOptions } from './deployApprovals'
import { failingAppsQueryOptions } from './appPages'
import { certificatesQueryOptions } from './certificates'
import { nodeListQueryOptions } from './nodes'
import { assessDiskPressure } from '../lib/diskPressure'
import { useDiskFloors } from './diskFloors'
import { failedDeploysQueryOptions } from './failedDeploys'
import { systemDoctorAttentionQueryOptions } from './systemDoctor'
import { systemStatusQueryOptions } from './systemStatus'
import { updatesQueryOptions } from './updates'

const REFRESH_MS = 30_000
const NOW_TICK_MS = 15_000

// Each source is optional: a failing or forbidden endpoint drops its own
// items instead of blocking the whole view.
export function useAttentionItems() {
  useEnvironmentScope()
  // A source the change stream covers polls slowly while it is live.
  const opts = (topic?: string) =>
    ({
      retry: false,
      refetchInterval: () => liveMs(REFRESH_MS, topic),
    }) as const
  // Crashes and node heartbeat never publish, so these two keep the plain pace.
  const plain = { retry: false, refetchInterval: REFRESH_MS } as const
  const apps = useQuery({ ...failingAppsQueryOptions(), ...plain })
  const nodes = useQuery({ ...nodeListQueryOptions(), ...plain })
  const certs = useQuery({
    ...certificatesQueryOptions(),
    ...opts('certificates'),
  })
  const doctor = useQuery({ ...systemDoctorAttentionQueryOptions(), ...opts() })
  const failed = useQuery({
    ...failedDeploysQueryOptions(),
    ...opts('deploys'),
  })
  const status = useQuery({ ...systemStatusQueryOptions(), ...opts() })
  const updates = useQuery({ ...updatesQueryOptions(), ...opts() })
  const feed = useQuery({ ...attentionFeedQueryOptions(), ...opts('deploys') })
  const feedPartial = useQuery({
    ...attentionFeedQueryOptions(),
    ...opts('deploys'),
    select: (f) => f.incomplete,
  })
  const devices = useLiveDeviceAuthRequests()
  const activity = useDeviceActivity()
  const approvals = useQuery({
    ...deployApprovalListQueryOptions('pending'),
    ...opts('deploys'),
  })
  const { t } = useTranslation('attention', { useSuspense: false })
  useTranslation(['attentionList', 'certStatus', 'statusText'], {
    useSuspense: false,
  })
  const now = useNow(NOW_TICK_MS)

  const diskFloors = useDiskFloors()
  const { isSnoozed } = useSnoozed()

  const base = buildAttentionItems({
    apps: apps.data,
    nodes: nodes.data,
    certs: certs.data,
    doctor: doctor.data,
    failedDeploys: failed.data,
    disk: status.data ? assessDiskPressure(status.data, diskFloors) : undefined,
    updates: updates.data,
  })
  const waiting = buildWaitingItems({
    deviceLogins: devices.data,
    resolvedLogins: activity.data,
    feed: feed.data,
    approvals: approvals.data,
    certs: certs.data,
    nodes: nodes.data,
    now,
    t,
  })
  // Silences decide which repeat stays, so muting one never hides the other.
  const items = dropCovered(
    rankAttentionItems([...coverDisk(base, feed.data), ...waiting]),
    isSnoozed,
  )

  // The oldest of the core sources, so the page never claims to be fresher than it is.
  const core = [apps, nodes, failed]
  const loadedAt = core.map((q) => q.dataUpdatedAt).filter((at) => at > 0)

  return {
    items,
    checkedAt: loadedAt.length > 0 ? Math.min(...loadedAt) : 0,
    refresh: () => {
      for (const q of [
        ...core,
        certs,
        doctor,
        status,
        updates,
        feed,
        approvals,
      ]) {
        void q.refetch()
      }
    },
    incomplete:
      feedPartial.data === true ||
      sourcesIncomplete([
        apps.error,
        nodes.error,
        failed.error,
        certs.error,
        feed.error,
        approvals.error,
      ]),
    isLoading:
      apps.isLoading || nodes.isLoading || certs.isLoading || doctor.isLoading,
  }
}
