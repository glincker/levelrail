import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useVirtualizer } from '@tanstack/react-virtual'
import { BroomGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { useIsRoot } from '../hooks/useIsRoot'
import { formatBytes } from '../lib/modelPreflight'
import { useModelCache } from '../queries/modelPreflight'
import type { CacheEntry, CacheNode } from '../types/modelPreflight'
import { InfoTip, RelativeTime, SkeletonList, StatusPill } from './kit'
import { PruneModelCacheDialog } from './PruneModelCacheDialog'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

const ROW_HEIGHT = 60
const VIRTUALIZE_ABOVE = 50

function entryState(e: CacheEntry): {
  tone: 'success' | 'warning' | 'neutral'
  id: string
} {
  if (e.prunable) return { tone: 'warning', id: 'prunable' }
  if (e.in_use) return { tone: 'success', id: 'inUse' }
  if (e.configured) return { tone: 'success', id: 'configured' }
  return { tone: 'neutral', id: 'kept' }
}

function CacheRow({
  entry,
  unusedDays,
}: {
  entry: CacheEntry
  unusedDays: number
}) {
  const state = entryState(entry)
  const t = useUntypedNamespaceT('models')
  return (
    <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-3 border-b border-border px-4 py-2 text-sm last:border-b-0">
      <div className="min-w-0">
        <p className="truncate font-mono text-xs text-foreground">
          <ClipReveal text={entry.volume} />
          {entry.volume}
        </p>
        <p className="truncate text-xs text-muted-foreground">
          {entry.model
            ? t('cache.usedBy', { model: entry.model })
            : t('cache.noModel')}
          {entry.duplicate_of
            ? `, ${t('cache.duplicate', { volume: entry.duplicate_of })}`
            : ''}
        </p>
      </div>
      <span className="text-foreground">
        {entry.size_bytes === null
          ? t('cache.sizeUnknown')
          : formatBytes(entry.size_bytes)}
      </span>
      <span className="text-xs text-muted-foreground">
        {entry.last_used_at ? (
          <>
            {t('cache.used')} <RelativeTime at={entry.last_used_at} />
          </>
        ) : (
          t('cache.lastUseUnknown')
        )}
        {entry.unused ? ` (${t('cache.overDays', { days: unusedDays })})` : ''}
      </span>
      <StatusPill
        tone={state.tone}
        label={t(`cache.state.${state.id}`)}
        size="sm"
        title={entry.keep_reason}
      />
    </div>
  )
}

function VirtualCacheEntries({
  node,
  unusedDays,
}: {
  node: CacheNode
  unusedDays: number
}) {
  const parentRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: node.entries.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 8,
  })
  return (
    <div
      ref={parentRef}
      className="max-h-80 overflow-auto rounded-lg border border-border bg-card"
    >
      <div className="relative" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((row) => {
          const entry = node.entries[row.index]
          if (!entry) return null
          return (
            <div
              key={row.key}
              className="absolute top-0 left-0 w-full"
              style={{ transform: `translateY(${row.start}px)` }}
            >
              <CacheRow entry={entry} unusedDays={unusedDays} />
            </div>
          )
        })}
      </div>
    </div>
  )
}

function CacheEntries({
  node,
  unusedDays,
}: {
  node: CacheNode
  unusedDays: number
}) {
  if (node.entries.length > VIRTUALIZE_ABOVE) {
    return <VirtualCacheEntries node={node} unusedDays={unusedDays} />
  }
  return (
    <div className="max-h-80 overflow-auto rounded-lg border border-border bg-card">
      {node.entries.map((entry) => (
        <CacheRow key={entry.volume} entry={entry} unusedDays={unusedDays} />
      ))}
    </div>
  )
}

function NodeCache({
  node,
  unusedDays,
}: {
  node: CacheNode
  unusedDays: number
}) {
  const isRoot = useIsRoot()
  const t = useUntypedNamespaceT('models')
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-foreground">
          <span className="font-medium">{node.name}</span>
          <span className="text-muted-foreground">
            {' '}
            {t('cache.totals', {
              total: formatBytes(node.total_bytes),
              unique: formatBytes(node.unique_bytes),
            })}
            {node.disk_free_bytes !== null
              ? `, ${t('cache.diskFree', { size: formatBytes(node.disk_free_bytes) })}`
              : ''}
          </span>
        </p>
        {node.supported && isRoot ? (
          <PruneModelCacheDialog
            reclaimableBytes={node.reclaimable_bytes}
            unusedDays={unusedDays}
          />
        ) : null}
      </div>
      {node.message ? (
        <p className="text-xs text-muted-foreground">{node.message}</p>
      ) : null}
      {node.entries.length > 0 ? (
        <CacheEntries node={node} unusedDays={unusedDays} />
      ) : node.supported ? (
        <p className="text-xs text-muted-foreground">{t('cache.nodeEmpty')}</p>
      ) : null}
    </div>
  )
}

// Cached model weights per node, with a safe prune: volumes a model or
// container still uses are never offered for removal.
export function ModelCacheCard() {
  const { t } = useTranslation('models')
  const tm = useUntypedNamespaceT('models')
  const { data, isPending, isError, error, refetch } = useModelCache()
  if (isPending) return <SkeletonList rows={2} />
  if (isError) {
    return (
      <div
        role="alert"
        className="flex items-center gap-3 text-sm text-destructive"
      >
        <span>{error.message}</span>
        <Button size="sm" variant="outline" onClick={() => void refetch()}>
          {tm('cache.retry')}
        </Button>
      </div>
    )
  }
  const hasAny = data.nodes.some((n) => n.entries.length > 0)
  if (!hasAny && data.nodes.every((n) => !n.message)) {
    return (
      <EmptyState
        icon={<ServerGlassIcon className="size-6" />}
        title={t('empty.cache.title')}
        description={t('empty.cache.description')}
      />
    )
  }
  return (
    <div className="space-y-4">
      <p className="flex items-center gap-1 text-xs text-muted-foreground">
        <BroomGlassIcon className="size-5" aria-hidden="true" />
        {tm('cache.unusedMeans', { days: data.unused_days })}
        <InfoTip label={tm('cache.measured')}>{data.note}</InfoTip>
      </p>
      {data.nodes.map((n) => (
        <NodeCache
          key={n.node_id || n.name}
          node={n}
          unusedDays={data.unused_days}
        />
      ))}
    </div>
  )
}
