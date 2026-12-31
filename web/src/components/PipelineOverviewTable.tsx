import { useTranslation } from 'react-i18next'
import { useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { useVirtualizer } from '@tanstack/react-virtual'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatSeconds } from '../lib/pipelineOverview'
import { STATUS_VARIANT } from '../lib/pipelineStatus'
import type { PipelineRunRow } from '../types/pipelineOverview'
import { PipelineStatusIcon } from './PipelineStatusBadge'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Below md a row is a wrapped card with the run name first; from md it is a grid line.
const GRID =
  'md:grid md:grid-cols-[minmax(7rem,9rem)_minmax(0,2fr)_minmax(0,1fr)_minmax(0,1.5fr)_minmax(0,1.5fr)_5rem] md:items-center md:gap-3 md:px-4'
const ROW = `flex flex-wrap items-center gap-x-3 gap-y-1 px-3 ${GRID}`

function StatusCell({ row }: { row: PipelineRunRow }) {
  const { t } = useTranslation('pipelines')
  const label = row.hold_pending
    ? t('status.held')
    : row.approval_pending
      ? t('status.waiting_approval')
      : t(`status.${row.status}`)
  const variant =
    row.hold_pending || row.approval_pending
      ? 'warning'
      : STATUS_VARIANT[row.status]
  return (
    <Badge variant={variant}>
      <PipelineStatusIcon status={row.status} />
      {label}
    </Badge>
  )
}

function RunRow({ row }: { row: PipelineRunRow }) {
  return (
    <Link
      to="/apps/$name/pipelines/runs/$runId"
      params={{ name: row.app, runId: row.id }}
      className={`${ROW} border-b border-border py-2 text-sm hover:bg-muted/50`}
    >
      <StatusCell row={row} />
      <span className="order-first basis-full break-words text-foreground md:order-none md:basis-auto md:truncate">
        <span className="font-medium">{row.app}</span> / {row.pipeline} #
        {row.number}
      </span>
      <span className="truncate text-xs text-muted-foreground">
        <ClipReveal text={row.trigger} />
        {row.trigger}
      </span>
      <span className="truncate font-mono text-xs text-muted-foreground">
        <ClipReveal
          text={[row.ref, row.short_sha].filter(Boolean).join(' @ ')}
        />
        {[row.ref, row.short_sha].filter(Boolean).join(' @ ')}
      </span>
      <span className="truncate text-xs text-muted-foreground">
        <ClipReveal text={formatDateTime(new Date(row.created_at))} />
        {formatDateTime(new Date(row.created_at))}
      </span>
      <span className="text-xs tabular-nums text-muted-foreground">
        {formatSeconds(row.duration_seconds)}
      </span>
    </Link>
  )
}

export function PipelineOverviewTable({
  rows,
  hasMore,
  loadingMore,
  onLoadMore,
}: {
  rows: PipelineRunRow[]
  hasMore: boolean
  loadingMore: boolean
  onLoadMore: () => void
}) {
  const { t: tp } = useTranslation('panelCopy')
  const { t: tCommon } = useTranslation('common')
  const parentRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 44,
    overscan: 8,
  })
  return (
    <div className="space-y-2">
      <div
        ref={parentRef}
        className="h-[60vh] overflow-auto rounded-lg border border-border bg-card"
      >
        <div
          className={`${GRID} sticky top-0 z-10 hidden border-b border-border bg-card py-2 text-[13px] font-medium text-muted-foreground`}
        >
          <span>{tp('more.run.status')}</span>
          <span>{tp('more.run.run')}</span>
          <span>{tp('more.run.trigger')}</span>
          <span>{tp('more.run.ref')}</span>
          <span>{tp('more.run.started')}</span>
          <span>{tp('more.run.duration')}</span>
        </div>
        <div
          style={{ height: virtualizer.getTotalSize(), position: 'relative' }}
        >
          {virtualizer.getVirtualItems().map((v) => {
            const row = rows[v.index]
            if (!row) {
              return null
            }
            return (
              <div
                key={v.key}
                data-index={v.index}
                ref={virtualizer.measureElement}
                style={{
                  position: 'absolute',
                  top: 0,
                  left: 0,
                  width: '100%',
                  transform: `translateY(${v.start}px)`,
                }}
              >
                <RunRow row={row} />
              </div>
            )
          })}
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-center gap-3">
        <span className="text-xs text-muted-foreground">
          {tCommon(hasMore ? 'loadMore.moreAvailable' : 'loadMore.allLoaded', {
            count: rows.length,
          })}
        </span>
        {hasMore ? (
          <Button
            variant="outline"
            size="sm"
            disabled={loadingMore}
            onClick={onLoadMore}
          >
            {loadingMore
              ? `${tCommon('loader.label')}...`
              : tCommon('loadMore.button')}
          </Button>
        ) : null}
      </div>
    </div>
  )
}
