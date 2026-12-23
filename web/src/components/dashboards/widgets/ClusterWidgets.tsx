import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { HealthRow, type HealthState } from '@/components/ui/health-row'
import {
  useAllClusterDeployments,
  useAllClusterHealth,
  useAllClusterNodes,
  useAllClusterWorkloads,
  useRolloutHistories,
  type RolloutRef,
} from '@/queries/clusterOverview'
import { BigStat, Muted, WidgetSkeleton } from './parts'
import { useClusterGate } from './clusterParts'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const NOT_READY_ROWS = 5
const ROLLOUT_APPS = 8
const ROLLOUT_ROWS = 5

const linkClass =
  'rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none'

function K8sMark() {
  return <BrandIcon name="kubernetes" className="size-4 shrink-0" />
}

/** One LED row per connected cluster, from its health endpoint. */
export function ClusterHealthWidget() {
  const { t } = useTranslation('dashboards')
  const { clusters, gate } = useClusterGate()
  const health = useAllClusterHealth(clusters)
  if (gate) return gate
  return (
    <ul className="divide-y divide-border">
      {clusters.map((c, i) => {
        const h = health[i]
        const d = h?.data
        let state: HealthState = 'warn'
        let reason = t('k8s.checking')
        if (h?.error) {
          state = 'fault'
          reason = t('k8s.unreachable')
        } else if (d) {
          state = d.healthy ? 'ok' : 'warn'
          reason = t('k8s.nodesReady', {
            ready: d.nodes_ready,
            total: d.node_count,
          })
          if (d.server_version) reason += `, ${d.server_version}`
        }
        return (
          <HealthRow
            key={c.name}
            state={state}
            stateText={t(`k8s.state.${state}`)}
            title={
              <Link
                to="/clusters/$name"
                params={{ name: c.name }}
                className={`${linkClass} inline-flex items-center gap-1.5`}
              >
                <K8sMark />
                {c.name}
              </Link>
            }
            reason={reason}
          />
        )
      })}
    </ul>
  )
}

/** Ready and total nodes across clusters, naming the ones that are not ready. */
export function ClusterNodesWidget() {
  const { t } = useTranslation('dashboards')
  const { clusters, gate } = useClusterGate()
  const nodes = useAllClusterNodes(clusters)
  if (gate) return gate
  if (nodes.some((n) => n.isLoading)) return <WidgetSkeleton />
  const failed = nodes.filter((n) => n.error).length
  const all = nodes.flatMap((n, i) =>
    (n.data ?? []).map((x) => ({ ...x, cluster: clusters[i]?.name ?? '' })),
  )
  if (all.length === 0) {
    return <Muted>{t(failed > 0 ? 'fleet.loadFailed' : 'k8s.noNodes')}</Muted>
  }
  const ready = all.filter((n) => n.ready).length
  const down = all.filter((n) => !n.ready).slice(0, NOT_READY_ROWS)
  return (
    <div className="space-y-2">
      <BigStat
        value={`${String(ready)} / ${String(all.length)}`}
        label={t('k8s.nodesReadyLabel')}
        tone={ready < all.length ? 'warning' : undefined}
      />
      {down.length > 0 ? (
        <ul className="space-y-1 text-sm">
          {down.map((n) => (
            <li key={`${n.cluster}/${n.name}`} className="flex gap-2">
              <TruncatedText as="span" text={n.name} className="truncate" />
              <TruncatedText
                as="span"
                text={n.cluster}
                className="truncate text-xs text-muted-foreground"
              />
            </li>
          ))}
        </ul>
      ) : null}
      {failed > 0 ? <Muted>{t('k8s.someFailed')}</Muted> : null}
    </div>
  )
}

/** Existing Deployments split into healthy, degraded and scaled to zero (first page per cluster). */
export function ClusterWorkloadsWidget() {
  const { t } = useTranslation('dashboards')
  const { clusters, gate } = useClusterGate()
  const pages = useAllClusterWorkloads(clusters)
  if (gate) return gate
  if (pages.some((p) => p.isLoading)) return <WidgetSkeleton />
  const failed = pages.filter((p) => p.error).length
  const list = pages.flatMap((p) => p.data?.workloads ?? [])
  if (list.length === 0) {
    return (
      <Muted>{t(failed > 0 ? 'fleet.loadFailed' : 'k8s.noWorkloads')}</Muted>
    )
  }
  const zero = list.filter((w) => w.desired_replicas === 0).length
  const healthy = list.filter(
    (w) => w.desired_replicas > 0 && w.ready_replicas >= w.desired_replicas,
  ).length
  const degraded = list.length - zero - healthy
  const partial = pages.some((p) => p.data?.truncated)
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-x-6 gap-y-2">
        <BigStat value={healthy} label={t('k8s.healthy')} tone="success" />
        <BigStat
          value={degraded}
          label={t('k8s.degraded')}
          tone={degraded > 0 ? 'danger' : undefined}
        />
        <BigStat value={zero} label={t('k8s.scaledToZero')} />
      </div>
      {partial ? <Muted>{t('k8s.firstPage')}</Muted> : null}
    </div>
  )
}

/** Levelrail-managed apps per cluster, from the deployments endpoint. */
export function AppsOnClustersWidget() {
  const { t } = useTranslation('dashboards')
  const { clusters, gate } = useClusterGate()
  const deps = useAllClusterDeployments(clusters)
  if (gate) return gate
  if (deps.some((d) => d.isLoading)) return <WidgetSkeleton />
  return (
    <ul className="space-y-1 text-sm">
      {clusters.map((c, i) => {
        const d = deps[i]
        return (
          <li key={c.name}>
            <Link
              to="/clusters/$name"
              params={{ name: c.name }}
              className={`${linkClass} flex items-center justify-between gap-3`}
            >
              <span className="flex min-w-0 items-center gap-1.5">
                <K8sMark />
                <span className="truncate">
                  <ClipReveal text={c.name} />
                  {c.name}
                </span>
              </span>
              <span className="shrink-0 tabular-nums text-muted-foreground">
                {d?.error
                  ? t('k8s.unreachable')
                  : t('k8s.appCount', { count: d?.data?.length ?? 0 })}
              </span>
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

/** The newest revision of each app Levelrail deployed to a cluster, most recent first. */
export function RolloutActivityWidget() {
  const { t } = useTranslation('dashboards')
  const { clusters, gate } = useClusterGate()
  const deps = useAllClusterDeployments(clusters)
  const refs: RolloutRef[] = deps
    .flatMap((d, i) =>
      (d.data ?? []).map((x) => ({
        cluster: clusters[i]?.name ?? '',
        app: x.app,
      })),
    )
    .slice(0, ROLLOUT_APPS)
  const history = useRolloutHistories(refs)
  if (gate) return gate
  if (deps.some((d) => d.isLoading) || history.some((h) => h.isLoading)) {
    return <WidgetSkeleton />
  }
  const rows = history
    .flatMap((h, i) => {
      const cur = h.data?.revisions.find((r) => r.current)
      return cur && refs[i] ? [{ ref: refs[i], rev: cur }] : []
    })
    .sort(
      (a, b) =>
        new Date(b.rev.created).getTime() - new Date(a.rev.created).getTime(),
    )
    .slice(0, ROLLOUT_ROWS)
  if (rows.length === 0) return <Muted>{t('k8s.noRollouts')}</Muted>
  return (
    <ul className="space-y-1 text-sm">
      {rows.map(({ ref, rev }) => (
        <li
          key={`${ref.cluster}/${ref.app}`}
          className="flex items-baseline justify-between gap-3"
        >
          <span className="truncate">
            {ref.app}{' '}
            <span className="text-xs text-muted-foreground">
              {t('k8s.revision', { n: rev.revision, cluster: ref.cluster })}
            </span>
          </span>
          <span className="shrink-0 text-xs text-muted-foreground">
            <RelativeTime at={rev.created} />
          </span>
        </li>
      ))}
    </ul>
  )
}
