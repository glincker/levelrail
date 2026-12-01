import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { isClustersOff } from '@/queries/clusters'
import { useClusterOverviewList } from '@/queries/clusterOverview'
import type { Cluster } from '@/types/clusters'
import { Muted, WidgetSkeleton } from './parts'

/** Resolves the cluster list for a widget; `gate` is a message to show instead of the body. */
export function useClusterGate(): {
  clusters: Cluster[]
  gate: ReactNode
} {
  const { t } = useTranslation('dashboards')
  const q = useClusterOverviewList()
  if (q.isLoading) return { clusters: [], gate: <WidgetSkeleton /> }
  if (q.error) {
    return {
      clusters: [],
      gate: (
        <Muted>
          {isClustersOff(q.error) ? t('k8s.off') : t('fleet.loadFailed')}
        </Muted>
      ),
    }
  }
  const clusters = q.data ?? []
  if (clusters.length === 0) {
    return { clusters, gate: <Muted>{t('k8s.none')}</Muted> }
  }
  return { clusters, gate: null }
}
