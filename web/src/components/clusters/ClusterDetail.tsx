import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import type { ClusterKind } from '../../types/clusters'
import {
  isAgentOffline,
  useClusterHealth,
  useClusterNamespaces,
  useClusterNodes,
} from '../../queries/clusters'
import { AgentStatus } from './AgentStatus'
import { OtherWorkloadsCard } from './OtherWorkloadsCard'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function ClusterDetail({
  name,
  kind,
}: Readonly<{ name: string; kind?: ClusterKind }>) {
  const { t } = useTranslation('clusters')
  const health = useClusterHealth(name, true)
  const nodes = useClusterNodes(name, true)
  const namespaces = useClusterNamespaces(name, true)

  return (
    <div className="grid gap-4 border-t border-border bg-muted/30 px-3 py-3 md:grid-cols-2">
      {kind ? (
        <p className="flex items-center gap-2 text-xs text-muted-foreground md:col-span-2">
          {t('kind.label')}
          <Badge variant={kind === 'local' ? 'warning' : 'muted'}>
            {t(`kind.${kind}`)}
          </Badge>
        </p>
      ) : null}
      <section
        aria-label={t('health.title')}
        className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm md:col-span-2"
      >
        <h3 className="text-xs font-semibold text-muted-foreground uppercase">
          {t('health.title')}
        </h3>
        {health.isPending ? (
          <Skeleton className="h-5 w-48" />
        ) : health.isError ? (
          <p className="text-sm text-muted-foreground">
            {t('health.unavailable')}
          </p>
        ) : (
          <>
            <Badge variant={health.data.healthy ? 'success' : 'warning'}>
              {health.data.healthy ? t('health.healthy') : t('health.degraded')}
            </Badge>
            <span>
              {t('health.version')}{' '}
              <span className="font-medium tabular-nums">
                {health.data.server_version}
              </span>
            </span>
            <span>
              {t('health.nodesReady', {
                ready: health.data.nodes_ready,
                total: health.data.node_count,
              })}
            </span>
            <span className="tabular-nums">
              {t('health.ratio', {
                percent: Math.round(health.data.ready_ratio * 100),
              })}
            </span>
            {kind === 'agent' || health.data.agent_connected !== undefined ? (
              <AgentStatus health={health.data} />
            ) : null}
          </>
        )}
      </section>
      <section aria-label={t('detail.nodes')} className="min-w-0">
        <h3 className="mb-1 text-xs font-semibold text-muted-foreground uppercase">
          {t('detail.nodes')}
        </h3>
        {nodes.isPending ? (
          <Skeleton className="h-5 w-40" />
        ) : nodes.isError ? (
          <p className="text-sm text-destructive">
            {isAgentOffline(nodes.error)
              ? t('agent.offline')
              : nodes.error.message}
          </p>
        ) : nodes.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('detail.noNodes')}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {nodes.data.map((n) => (
              <li
                key={n.name}
                className="flex flex-wrap items-center gap-2 text-sm"
              >
                <TruncatedText
                  as="span"
                  text={n.name}
                  className="min-w-0 truncate font-medium"
                />
                <Badge variant={n.ready ? 'success' : 'warning'}>
                  {n.ready ? t('detail.ready') : t('detail.notReady')}
                </Badge>
                {n.roles.length > 0 ? (
                  <span className="text-xs text-muted-foreground">
                    {n.roles.join(', ')}
                  </span>
                ) : null}
                <span className="ml-auto text-xs text-muted-foreground tabular-nums">
                  {n.kubelet_version}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section aria-label={t('detail.namespaces')} className="min-w-0">
        <h3 className="mb-1 text-xs font-semibold text-muted-foreground uppercase">
          {t('detail.namespaces')}
        </h3>
        {namespaces.isPending ? (
          <Skeleton className="h-5 w-40" />
        ) : namespaces.isError ? (
          <p className="text-sm text-destructive">{namespaces.error.message}</p>
        ) : namespaces.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('detail.noNamespaces')}
          </p>
        ) : (
          <ul className="flex flex-wrap gap-1.5">
            {namespaces.data.map((ns) => (
              <li key={ns.name}>
                <Badge variant="outline">{ns.name}</Badge>
              </li>
            ))}
          </ul>
        )}
      </section>
      <OtherWorkloadsCard name={name} />
    </div>
  )
}
