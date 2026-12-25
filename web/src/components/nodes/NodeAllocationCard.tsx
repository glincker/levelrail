import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDimension } from '../../lib/placementFormat'
import { nodeRoom } from '../../lib/reserveRoom'
import { useNodeReservations } from '../../queries/nodeReservations'
import { useNodeAllocations } from '../../queries/placementDecision'
import type { PlacementDimension } from '../../types/placementDecision'
import { NodeReservations } from './NodeReservations'

function DimensionBar({
  d,
  reserved,
}: {
  d: PlacementDimension
  reserved: number
}) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  const label = t(`allocation.dimension.${d.name}`)
  if (d.allocatable === null) {
    return (
      <div className="space-y-1">
        <p className="text-sm font-medium text-foreground">{label}</p>
        <p className="text-xs text-muted-foreground">
          {t('allocation.unknown')}
        </p>
      </div>
    )
  }
  const pct =
    d.allocatable > 0 ? Math.round((d.requested / d.allocatable) * 100) : 0
  return (
    <div className="space-y-1">
      <div className="flex items-baseline justify-between gap-2">
        <p className="text-sm font-medium text-foreground">{label}</p>
        <p
          className={
            pct > 100
              ? 'text-xs text-destructive tabular-nums'
              : 'text-xs text-muted-foreground tabular-nums'
          }
        >
          {t(
            d.name === 'disk' ? 'allocation.usedOf' : 'allocation.requestedOf',
            {
              used: formatDimension(d, d.requested),
              total: formatDimension(d, d.allocatable),
              pct,
            },
          )}
        </p>
      </div>
      <Progress
        value={Math.min(pct, 100)}
        aria-label={t('allocation.barLabel', { name: label, pct })}
      />
      {reserved > 0 ? (
        <p className="text-xs text-muted-foreground tabular-nums">
          {t('nodeReserve:includes', { amount: formatDimension(d, reserved) })}
        </p>
      ) : null}
    </div>
  )
}

// Requested versus allocatable CPU, memory and disk for one node, from the
// fleet-wide GET /api/v1/nodes/allocations (one request, no per-node fetch).
export function NodeAllocationCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  const allocations = useNodeAllocations()
  const node = allocations.data?.nodes.find((n) => n.node_id === nodeId)
  const { can } = useAbilities()
  const reservations = useNodeReservations(nodeId, can('root'))
  const reservedOf = {
    cpu: reservations.data?.cpu_milli_reserved ?? 0,
    memory: reservations.data?.memory_bytes_reserved ?? 0,
    disk: 0,
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('allocation.title')}</CardTitle>
        <CardDescription>{t('allocation.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {allocations.isPending ? (
          <Skeleton className="h-20 w-full" />
        ) : allocations.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription className="space-y-2">
              <p>
                {t('allocation.loadFailed')} {allocations.error.message}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void allocations.refetch()}
              >
                {t('placement.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : !node ? (
          <p className="text-sm text-muted-foreground">
            {t('allocation.empty')}
          </p>
        ) : (
          <>
            {node.dimensions.map((d) => (
              <DimensionBar key={d.name} d={d} reserved={reservedOf[d.name]} />
            ))}
            <p className="text-xs text-muted-foreground">
              {t('allocation.policy', {
                cpu: allocations.data.policy.cpu_overcommit_percent,
                memory: allocations.data.policy.memory_overcommit_percent,
                disk: allocations.data.policy.min_free_disk_percent,
                workloads: node.workloads,
              })}
            </p>
            {reservations.isLoading ? (
              <Skeleton className="h-12 w-full" />
            ) : reservations.isError ? (
              <Alert variant="destructive">
                <AlertDescription className="space-y-2">
                  <p>
                    {t('nodeReserve:loadFailed')} {reservations.error.message}
                  </p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => void reservations.refetch()}
                  >
                    {t('placement.retry')}
                  </Button>
                </AlertDescription>
              </Alert>
            ) : reservations.data ? (
              <NodeReservations
                key={nodeId}
                nodeId={nodeId}
                data={reservations.data}
                room={nodeRoom(node.dimensions, allocations.data.policy)}
              />
            ) : null}
          </>
        )}
      </CardContent>
    </Card>
  )
}
