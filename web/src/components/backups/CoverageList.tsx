import { lazy, Suspense, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import { ListKeyboardHint } from '@/components/ListKeyboardHint'
import { ListFilterInput } from '@/components/ListFilterInput'
import { useListFilter } from '@/components/useListFilter'
import { Button } from '@/components/ui/button'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { Badge } from '@/components/ui/badge'
import { formatDate } from '../../lib/format'
import type { CoverageRow, CoverageTarget } from '../../types/backupCoverage'
import { rowKey, rowLabel, VIRTUALIZE_AFTER } from './coverageHelpers'
import { BackUpShown } from './today/BackUpShown'
import { DayStrip } from './today/DayStrip'
import { ResourceLogo } from './today/ResourceLogo'
import { RowPrimaryAction } from './today/RowPrimaryAction'
import { STATUS_VARIANT } from './today/statusLook'
import { resourceStatus, worstFirst } from './today/todayModel'
import { ClipReveal } from '@/components/ui/ClipReveal'

const ResourcePanel = lazy(() => import('./today/ResourcePanel'))

const ROW_ESTIMATE_PX = 52

interface RowContext {
  targets: CoverageTarget[]
  onNeedTarget: () => void
  onOpen: (key: string) => void
}

function Row({
  row,
  targets,
  onNeedTarget,
  onOpen,
}: RowContext & { row: CoverageRow }) {
  const { t } = useTranslation(['backupsToday', 'backups'])
  const status = resourceStatus(row)
  return (
    <li
      data-list-row
      className="flex min-h-13 items-center gap-3 border-b border-border px-3 py-1.5 last:border-b-0"
    >
      <ResourceLogo row={row} />
      <div className="min-w-0 flex-1">
        <button
          type="button"
          aria-haspopup="dialog"
          className="block max-w-full truncate text-left text-sm font-medium underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => {
            onOpen(rowKey(row))
          }}
        >
          <ClipReveal text={rowLabel(row)} />
          {rowLabel(row)}
        </button>
        <p className="text-xs text-muted-foreground">
          {row.scratch
            ? t('backups:row.scratch')
            : row.last_backup_at
              ? t('lastRun', { date: formatDate(row.last_backup_at, '-') })
              : t('noRun')}
        </p>
      </div>
      {row.days?.length ? (
        <div className="hidden xl:block">
          <DayStrip days={row.days} />
        </div>
      ) : null}
      <div className="flex w-32 shrink-0 justify-end max-sm:hidden">
        <Badge variant={STATUS_VARIANT[status]}>{t(`status.${status}`)}</Badge>
      </div>
      <div className="flex shrink-0 justify-end sm:w-28">
        <RowPrimaryAction
          row={row}
          targets={targets}
          onNeedTarget={onNeedTarget}
        />
      </div>
    </li>
  )
}

function VirtualRows({
  rows,
  ...context
}: RowContext & { rows: CoverageRow[] }) {
  const parentRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getItemKey: (index) => {
      const row = rows[index]
      return row ? rowKey(row) : index
    },
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_ESTIMATE_PX,
    overscan: 6,
  })
  return (
    <div
      ref={parentRef}
      className="max-h-[max(20rem,calc(100dvh-23rem))] overflow-y-auto"
    >
      <ul className="relative" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((item) => {
          const row = rows[item.index]
          if (!row) return null
          return (
            <div
              key={rowKey(row)}
              ref={virtualizer.measureElement}
              data-index={item.index}
              className="absolute inset-x-0 top-0"
              style={{ transform: `translateY(${String(item.start)}px)` }}
            >
              <Row row={row} {...context} />
            </div>
          )
        })}
      </ul>
    </div>
  )
}

/** CoverageList shows every database and app volume, worst first, with one primary action. */
export function CoverageList({
  rows,
  targets,
  onNeedTarget,
}: {
  rows: CoverageRow[]
  targets: CoverageTarget[]
  onNeedTarget: () => void
}) {
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const { t } = useTranslation('backups')
  const [onlyUnprotected, setOnlyUnprotected] = useState(false)
  const [openKey, setOpenKey] = useState<string | null>(null)
  const sorted = worstFirst(rows)
  const opened = rows.find((row) => rowKey(row) === openKey)
  const context = { targets, onNeedTarget, onOpen: setOpenKey }
  const unprotected = sorted.filter((row) => row.state === 'unprotected')
  const { query, setQuery, shown } = useListFilter(
    onlyUnprotected ? unprotected : sorted,
    rowLabel,
  )
  const filters = [
    { only: false, label: t('coverage.filter.all', { n: rows.length }) },
    {
      only: true,
      label: t('coverage.filter.unprotected', { n: unprotected.length }),
    },
  ]
  return (
    <>
      <ListKeyboardHint open={hintOpen} onClose={closeHint} />
      {rows.length > 1 ? (
        <div className="mb-2 flex flex-wrap items-start gap-2">
          {shown.length > 0 || query ? (
            <ListFilterInput
              value={query}
              onChange={setQuery}
              matched={shown.length}
            />
          ) : null}
          {filters.map((f) => (
            <Button
              key={String(f.only)}
              variant={onlyUnprotected === f.only ? 'secondary' : 'outline'}
              aria-pressed={onlyUnprotected === f.only}
              onClick={() => {
                setOnlyUnprotected(f.only)
              }}
            >
              {f.label}
            </Button>
          ))}
          <BackUpShown rows={shown} />
        </div>
      ) : null}
      {shown.length === 0 && !query ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('coverage.filter.noneUnprotected')}
        </p>
      ) : null}
      <div
        ref={setListContainer}
        hidden={shown.length === 0}
        id="coverage-list"
        className="overflow-hidden rounded-lg border border-border bg-card"
      >
        {shown.length > VIRTUALIZE_AFTER ? (
          <VirtualRows rows={shown} {...context} />
        ) : (
          <ul className="max-h-[max(20rem,calc(100dvh-23rem))] overflow-y-auto">
            {shown.map((row) => (
              <Row key={rowKey(row)} row={row} {...context} />
            ))}
          </ul>
        )}
      </div>
      {opened ? (
        <Suspense fallback={null}>
          <ResourcePanel
            row={opened}
            targets={targets}
            onNeedTarget={onNeedTarget}
            onClose={() => {
              setOpenKey(null)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
