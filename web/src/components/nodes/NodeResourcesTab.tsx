import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { LoadError } from '../LoadError'
import { StatusLabel } from '../AppRow'
import { formatBytes } from '../../lib/format'
import {
  useNodeResources,
  type NodeResource,
} from '../../queries/nodeResources'
import { TruncatedText } from '@/components/ui/TruncatedText'

function ResourceName({ r }: { r: NodeResource }) {
  return r.kind === 'app' ? (
    <Link
      to="/apps/$name"
      params={{ name: r.name }}
      className="font-medium text-foreground hover:underline"
    >
      {r.name}
    </Link>
  ) : (
    <Link
      to="/databases/$name"
      params={{ name: r.name }}
      className="font-medium text-foreground hover:underline"
    >
      {r.name}
    </Link>
  )
}

function ResourceRows({ rows }: { rows: NodeResource[] }) {
  const { t } = useTranslation('nodes')
  const { t: td } = useTranslation('databases')
  return (
    <ul className="divide-y divide-border" aria-label={t('resourcesTab.list')}>
      {rows.map((r) => (
        <li
          key={`${r.kind}:${r.name}`}
          className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm"
        >
          <Badge variant="outline">{t(`resourcesTab.kind.${r.kind}`)}</Badge>
          <ResourceName r={r} />
          <TruncatedText
            as="span"
            text={r.detail}
            className="min-w-0 truncate text-muted-foreground"
          />
          <span className="ml-auto flex items-center gap-3 text-xs text-muted-foreground tabular-nums">
            <span>
              {r.memory_bytes
                ? t('resourcesTab.memory', {
                    value: formatBytes(r.memory_bytes),
                  })
                : t('resourcesTab.noLimit')}
            </span>
            {r.nano_cpus ? (
              <span>
                {t('resourcesTab.cpu', {
                  value: (r.nano_cpus / 1e9).toFixed(2),
                })}
              </span>
            ) : null}
            {r.replicas && r.replicas > 1 ? (
              <span>{t('resourcesTab.replicas', { count: r.replicas })}</span>
            ) : null}
            {r.provision_state ? (
              <span
                className={
                  r.provision_state === 'failed' ? 'text-destructive' : ''
                }
              >
                {r.provision_state === 'failed'
                  ? td('list.failedToCreate')
                  : td('list.notCreated')}
              </span>
            ) : (
              <StatusLabel status={r.health} />
            )}
          </span>
        </li>
      ))}
    </ul>
  )
}

function reserved(perReplica: number | undefined, r: NodeResource): number {
  return (perReplica ?? 0) * (r.replicas || 1)
}

/** NodeResourcesTab lists what is placed on a node and what a drain would move. */
export function NodeResourcesTab({
  nodeId,
  drainable = true,
}: {
  nodeId: string
  /** False for the control plane host, which cannot be drained. */
  drainable?: boolean
}) {
  const { t } = useTranslation('nodes')
  const query = useNodeResources(nodeId)
  // Largest reservation first, so what uses the node most is at the top.
  const rows = [...(query.data?.resources ?? [])].sort(
    (a, b) =>
      reserved(b.memory_bytes, b) - reserved(a.memory_bytes, a) ||
      reserved(b.nano_cpus, b) - reserved(a.nano_cpus, a),
  )
  const { t: tq } = useTranslation('quotaHeadroom')
  const placed =
    rows.length === 0 ? (
      <p className="text-sm text-muted-foreground">{t('resourcesTab.empty')}</p>
    ) : (
      <div className="space-y-1">
        <p className="text-xs text-muted-foreground">{tq('largestFirst')}</p>
        <ResourceRows rows={rows} />
      </div>
    )
  const dbs = rows.filter((r) => r.kind === 'database')
  const apps = rows.filter((r) => r.kind === 'app')

  let body: ReactNode
  if (query.isPending) {
    body = (
      <div className="space-y-2" aria-hidden="true">
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-4 w-2/3" />
      </div>
    )
  } else if (query.isError) {
    body = (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  } else if (!drainable) {
    body = placed
  } else {
    body = (
      <Tabs defaultValue="placed">
        <TabsList>
          <TabsTrigger value="placed">
            {t('resourcesTab.placedTab', { count: rows.length })}
          </TabsTrigger>
          <TabsTrigger value="drain">{t('resourcesTab.drainTab')}</TabsTrigger>
        </TabsList>
        <TabsContent value="placed" className="pt-2">
          {placed}
        </TabsContent>
        <TabsContent value="drain" className="space-y-2 pt-2">
          <p className="text-sm text-foreground" role="status">
            {rows.length === 0
              ? t('resourcesTab.drainNothing')
              : t('resourcesTab.drainSummary', {
                  apps: apps.length,
                  databases: dbs.length,
                })}
          </p>
          {rows.length > 0 ? (
            <>
              <p className="text-xs text-muted-foreground">
                {t('resourcesTab.drainOrder')}
              </p>
              <ResourceRows rows={[...dbs, ...apps]} />
            </>
          ) : null}
        </TabsContent>
      </Tabs>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('resourcesTab.title')}</CardTitle>
      </CardHeader>
      <CardContent aria-live="polite" aria-busy={query.isPending}>
        {body}
      </CardContent>
    </Card>
  )
}

export default NodeResourcesTab
