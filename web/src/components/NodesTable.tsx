import {
  Fragment,
  lazy,
  Suspense,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Term } from '@/components/ui/term'
import {
  LockGlassIcon,
  LockOpenGlassIcon,
  MaximizeGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import {
  nextNodeSort,
  sortNodes,
  type NodeSort,
  type NodeSortKey,
} from './nodes/nodeListFilter'
import { Button } from '@/components/ui/button'
import { SortHeader } from '@/components/ui/sort-header'
import { StatusPill } from '@/components/kit/StatusPill'
import type { Tone } from '@/components/kit/tone'
import { Badge } from '@/components/ui/badge'
import { DataTableCard } from '@/components/ui/data-table-card'
import { ProviderWarningChip } from './nodes/ProviderWarningChip'
import { NodeLifecycleChip } from './nodes/ServerLifecycle'
import {
  ROW_LINK_OVERLAY,
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { formatAge } from '../lib/format'
import type { NodeResource, NodeStatus } from '../types/nodeDetail'
import type { NodeResourceUsage } from '../types/fleetResourceUsage'
import { CordonNodeDialog } from './CordonNodeDialog'
import { DeleteNodeDialog } from './DeleteNodeDialog'
import { DrainNodeDialog } from './DrainNodeDialog'
import { NodeCertBadge } from './NodeCertBadge'
import { NodeNeverConnectedBadge } from './NodeNeverConnected'
import { HostCPULine } from './NodeUtilizationCells'
import { NodeTrends } from './nodes/NodeTrends'
import { NodeHealthGlyph } from './nodes/NodeHealthGlyph'
import { NodeUsageGauges } from './nodes/NodeUsageGauges'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Rare path (alert off or writable); keeps alert queries out of the nodes chunk.
const NodeDiskAlertBar = lazy(() => import('./nodes/NodeDiskAlertBar'))

// Connectivity and cordon are independent axes: nothing writes status
// "cordoned", schedulable carries that state, so the row shows both.
const STATUS_TONE: Record<NodeStatus, Tone> = {
  pending: 'neutral',
  online: 'success',
  offline: 'danger',
  cordoned: 'warning',
}

type DialogKind = 'cordon' | 'drain' | 'delete'

export function NodesTable({
  nodes,
  usageByNodeId,
  counts,
  focusedId,
  onAdd,
}: {
  nodes: readonly NodeResource[]
  usageByNodeId: ReadonlyMap<string, NodeResourceUsage>
  counts: ReadonlyMap<string, number>
  /** Row to scroll to and mark as the current one, e.g. a server just added. */
  focusedId?: string
  /** Shows a one line "Add another server" row in the card footer. */
  onAdd?: () => void
}) {
  const { t } = useTranslation('nodes')
  const [dialog, setDialog] = useState<{
    kind: DialogKind
    node: NodeResource
  } | null>(null)
  const [sort, setSort] = useState<NodeSort | null>(null)
  const rows = useMemo(
    () => sortNodes(nodes, sort, usageByNodeId),
    [nodes, sort, usageByNodeId],
  )
  const close = (open: boolean) => {
    if (!open) setDialog(null)
  }

  const columns = useMemo<ResponsiveColumn<NodeResource>[]>(() => {
    const sortHeader = (field: NodeSortKey) => {
      const dir = sort?.key === field ? sort.dir : null
      return (
        <SortHeader
          label={t(`list.${field}`)}
          dir={dir}
          sortedLabel={dir ? t(`list.sorted.${dir}`) : undefined}
          onSort={() => {
            setSort((current) => nextNodeSort(current, field))
          }}
        />
      )
    }
    return [
      {
        id: 'name',
        primary: true,
        header: sortHeader('name'),
        cardLabel: t('list.name'),
        cell: (node) => {
          const meta: { key: string; node: ReactNode }[] = []
          if (node.is_local) {
            meta.push({
              key: 'role',
              node: (
                <span className="font-medium text-state-accent">
                  {t('row.thisServer')}
                </span>
              ),
            })
          } else if (!node.accepts_app_workloads) {
            meta.push({ key: 'role', node: t('row.buildOnly') })
          } else {
            meta.push({ key: 'role', node: t('row.worker') })
          }
          const place = [node.provider, node.region, node.zone]
            .filter(Boolean)
            .join(' ')
          if (place) meta.push({ key: 'place', node: place })
          if (node.gpu?.present && node.gpu.runtime_installed) {
            meta.push({
              key: 'gpu',
              node: t('row.gpuFree', {
                free: node.gpu.free_gpus,
                total: node.gpu.gpu_count,
              }),
            })
          }
          const gpuWarn = node.gpu?.present && !node.gpu.runtime_installed
          return (
            <span className="flex min-w-48 flex-col gap-1">
              <Link
                to="/nodes/$id"
                params={{ id: node.id }}
                className={`truncate text-[15px] font-semibold tracking-[-0.01em] text-foreground ${ROW_LINK_OVERLAY}`}
              >
                <ClipReveal text={node.name} />
                {node.name}
              </Link>
              <span className="block min-w-0 text-xs break-words whitespace-normal text-muted-foreground">
                {meta.map((item, i) => (
                  <Fragment key={item.key}>
                    {i > 0 ? (
                      <span aria-hidden="true" className="mx-1.5">
                        &middot;
                      </span>
                    ) : null}
                    {item.node}
                  </Fragment>
                ))}
              </span>
              {
                <span className="flex min-w-0 max-w-full flex-wrap items-center gap-1.5 overflow-hidden empty:hidden">
                  {node.status === 'pending' || node.status === 'offline' ? (
                    <StatusPill
                      size="sm"
                      tone={STATUS_TONE[node.status]}
                      label={t(`status.${node.status}`)}
                    />
                  ) : null}
                  {node.lifecycle?.state === 'offline' ? null : (
                    <NodeLifecycleChip node={node} />
                  )}
                  <ProviderWarningChip node={node} />
                  {gpuWarn ? (
                    <Badge variant="warning">
                      {t('row.gpuFree', {
                        free: node.gpu?.free_gpus,
                        total: node.gpu?.gpu_count,
                      })}
                    </Badge>
                  ) : null}
                  <NodeNeverConnectedBadge node={node} />
                  <NodeCertBadge cert={node.cert} showOk={false} />
                  {node.agent?.outdated ? (
                    <Badge
                      variant="warning"
                      className="@5xl/rtable:hidden"
                      title={t('row.outdatedHint', {
                        min: node.agent.min_version ?? '',
                      })}
                    >
                      {t('row.outdated')}
                    </Badge>
                  ) : null}
                </span>
              }
            </span>
          )
        },
      },
      {
        id: 'address',
        header: t('list.address'),
        priority: 3,
        width: 'w-36',
        cell: (node) => (
          <TruncatedText
            as="span"
            text={
              node.address ??
              t(node.is_local ? 'list.thisMachine' : 'list.addressNotSet')
            }
            className="block font-mono text-xs text-muted-foreground"
          />
        ),
      },
      {
        id: 'usage',
        header: sortHeader('usage'),
        cardLabel: t('list.usage'),
        priority: 2,
        width: 'w-40',
        cell: (node) => (
          <span className="grid min-w-0 gap-2">
            <HostCPULine usage={usageByNodeId.get(node.id)} stealOnly />
            <NodeUsageGauges usage={usageByNodeId.get(node.id)} />
            {node.synthetic ? null : <NodeTrends nodeId={node.id} />}
          </span>
        ),
      },
      {
        id: 'resources',
        header: t('list.resources'),
        priority: 4,
        width: 'w-24',
        cell: (node) => {
          const count = counts.get(node.id)
          return (
            <span className="text-xs text-muted-foreground tabular-nums">
              {count === undefined ? '-' : t('list.resourceCount', { count })}
            </span>
          )
        },
      },
      {
        id: 'agent',
        header: <Term term="agent">{t('list.agent')}</Term>,
        cardLabel: t('list.agent'),
        priority: 4,
        width: 'w-28',
        cell: (node) => (
          <span className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
            <span className="font-mono">
              {node.agent?.version ??
                t(node.is_local ? 'list.agentBuiltIn' : 'list.agentUnknown')}
            </span>
            {node.agent?.outdated ? (
              <Badge
                variant="warning"
                title={t('row.outdatedHint', {
                  min: node.agent.min_version ?? '',
                })}
              >
                {t('row.outdated')}
              </Badge>
            ) : null}
          </span>
        ),
      },
      {
        id: 'lastSeen',
        header: sortHeader('lastSeen'),
        cardLabel: t('list.lastSeen'),
        priority: 2,
        width: 'w-28',
        cell: (node) => (
          <span
            className="flex items-center gap-1.5 text-xs text-muted-foreground"
            title={
              node.last_seen_at
                ? formatDateTime(new Date(node.last_seen_at))
                : t('list.never')
            }
          >
            <span
              role="img"
              aria-label={t(`status.${node.status}`)}
              className={`size-1.5 shrink-0 rounded-full ${node.status === 'online' ? 'bg-success' : 'bg-muted-foreground/50'}`}
            />
            {formatAge(node.last_seen_at, t('list.never'))}
          </span>
        ),
      },
    ]
  }, [t, usageByNodeId, counts, sort])

  return (
    <>
      <DataTableCard
        className="flex-1"
        title={t('list.cardTitle')}
        chip={
          <Suspense fallback={null}>
            <NodeDiskAlertBar />
          </Suspense>
        }
      >
        <ResponsiveTable
          flush
          rows={rows}
          columns={columns}
          getRowId={(n) => n.id}
          focusRowId={focusedId}
          getRowProps={(n) =>
            n.id === focusedId
              ? { 'aria-current': 'true', className: 'bg-state-selected' }
              : {}
          }
          ariaLabel={t('list.tableLabel')}
          leading={{
            width: 'w-16',
            header: <span className="sr-only">{t('list.icon')}</span>,
            cell: (node) => (
              <NodeHealthGlyph node={node} usage={usageByNodeId.get(node.id)} />
            ),
          }}
          actionsLabel={(node) => t('row.actions', { name: node.name })}
          actions={(node) =>
            node.synthetic
              ? []
              : [
                  {
                    id: 'cordon',
                    label: node.schedulable
                      ? t('cordon.trigger')
                      : node.lifecycle?.state === 'drained'
                        ? t('uncordon.undoDrain')
                        : t('uncordon.trigger'),
                    icon: node.schedulable ? (
                      <LockGlassIcon size="1.4em" />
                    ) : (
                      <LockOpenGlassIcon size="1.4em" />
                    ),
                    onSelect: () => {
                      setDialog({ kind: 'cordon', node })
                    },
                  },
                  {
                    id: 'drain',
                    label: t('drain.trigger'),
                    icon: <MaximizeGlassIcon size="1.4em" />,
                    onSelect: () => {
                      setDialog({ kind: 'drain', node })
                    },
                  },
                  {
                    id: 'delete',
                    label: t('delete.trigger'),
                    icon: <TrashGlassIcon size="1.4em" />,
                    tone: 'danger',
                    onSelect: () => {
                      setDialog({ kind: 'delete', node })
                    },
                  },
                ]
          }
        />
        {onAdd ? (
          <div className="flex h-11 items-center px-3">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-haspopup="dialog"
              onClick={onAdd}
            >
              <PlusGlassIcon size="1.4em" aria-hidden="true" />
              {t('list.addAnother')}
            </Button>
          </div>
        ) : null}
      </DataTableCard>
      {dialog?.kind === 'cordon' ? (
        <CordonNodeDialog
          node={dialog.node}
          control={{ open: true, onOpenChange: close, hideTrigger: true }}
        />
      ) : null}
      {dialog?.kind === 'drain' ? (
        <DrainNodeDialog
          node={dialog.node}
          control={{ open: true, onOpenChange: close, hideTrigger: true }}
        />
      ) : null}
      {dialog?.kind === 'delete' ? (
        <DeleteNodeDialog
          id={dialog.node.id}
          name={dialog.node.name}
          control={{ open: true, onOpenChange: close, hideTrigger: true }}
        />
      ) : null}
    </>
  )
}
