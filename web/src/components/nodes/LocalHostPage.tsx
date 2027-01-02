import { lazy, Suspense } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes } from '../../lib/format'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import { PageBanner } from '../PageBanner'
import { HostCPULine } from '../NodeUtilizationCells'
import { AppUsageCard } from '../serverUsage/AppUsageCard'
import { DiskMap } from '../serverUsage/DiskMap'
import { NodeUsageGauges } from './NodeUsageGauges'
import { LOCAL_NODE_ID } from './localNodeRow'

const NodeResourcesTab = lazy(() => import('./NodeResourcesTab'))
const NodeBaselineCard = lazy(() => import('./NodeBaselineCard'))

const LINKS = [
  { to: '/settings/updates', key: 'updates' },
  { to: '/settings/cleanup', key: 'cleanup' },
  { to: '/settings/system-status', key: 'status' },
] as const

/** Detail page for the control plane host when it has no node record. */
export function LocalHostPage({ usage }: { usage: NodeResourceUsage }) {
  const { t } = useTranslation('nodes')
  const amounts = [
    {
      key: 'memory',
      used:
        usage.memory_total_bytes !== undefined &&
        usage.memory_available_bytes !== undefined
          ? usage.memory_total_bytes - usage.memory_available_bytes
          : undefined,
      total: usage.memory_total_bytes,
    },
    {
      key: 'disk',
      used: usage.disk_used_bytes,
      total: usage.disk_total_bytes,
    },
  ]
  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <div>
        <Link
          to="/nodes"
          className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <ArrowLeftGlassIcon className="size-4.5" aria-hidden="true" />
          {t('detail.back')}
        </Link>
      </div>
      <PageBanner
        icon={<ServerGlassIcon size="1.4em" />}
        titleKey={usage.name}
        descriptionKey="nodes:localHost.description"
        size="compact"
        action={
          <>
            <Badge variant="info">{t('row.thisServer')}</Badge>
            <Badge variant="success">{t('localHost.online')}</Badge>
          </>
        }
      />

      <AppUsageCard nodeId={LOCAL_NODE_ID} />
      <DiskMap />

      <Card>
        <CardHeader>
          <CardTitle>{t('localHost.usage')}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap items-center gap-x-8 gap-y-4">
          <NodeUsageGauges usage={usage} />
          <dl className="grid grid-cols-2 gap-x-8 gap-y-3 text-sm sm:grid-cols-4">
            {amounts.map(({ key, used, total }) =>
              used === undefined || total === undefined ? null : (
                <div key={key}>
                  <dt className="text-xs text-muted-foreground uppercase">
                    {t(`localHost.${key}`)}
                  </dt>
                  <dd className="mt-1 tabular-nums">
                    {t('localHost.amount', {
                      used: formatBytes(used),
                      total: formatBytes(total),
                    })}
                  </dd>
                </div>
              ),
            )}
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('list.address')}
              </dt>
              <dd className="mt-1">{t('list.thisMachine')}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground uppercase">
                {t('list.agent')}
              </dt>
              <dd className="mt-1">{t('list.agentBuiltIn')}</dd>
            </div>
          </dl>
          <HostCPULine usage={usage} stealOnly />
        </CardContent>
      </Card>

      <Suspense fallback={<Skeleton className="h-24 w-full" />}>
        <NodeResourcesTab nodeId={LOCAL_NODE_ID} drainable={false} />
      </Suspense>

      <Suspense fallback={null}>
        <NodeBaselineCard nodeId={LOCAL_NODE_ID} />
      </Suspense>

      <Card>
        <CardHeader>
          <CardTitle>{t('localHost.manage')}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap gap-2">
          {LINKS.map((l) => (
            <Button
              key={l.to}
              variant="outline"
              size="sm"
              render={<Link to={l.to} />}
              nativeButton={false}
            >
              {t(`localHost.${l.key}`)}
            </Button>
          ))}
        </CardContent>
      </Card>
    </div>
  )
}

// ref: a86fb66267d4
