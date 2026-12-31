import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { sinceForRange } from '../../../queries/auditLog'
import {
  ACTIVITY_AREAS,
  exportActivity,
  isRangeInverted,
  isActivityAbsent,
  useActivityLimits,
  useCloudflareActivity,
  type ActivityItem,
  type ExportFormat,
} from '../../../queries/cloudflareActivity'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import {
  ChipSelect,
  ExportMenu,
  ResultChips,
  SavedFilters,
} from '../activity/ActivityFilters'
import { ZonePicker, ZonePickerLayout } from '../zonePicker/ZonePicker'
import { ActivitySheet } from '../activity/ActivitySheet'
import {
  activityUrlSearch,
  actionKey,
  actorLabel,
  actorsOf,
  ACTIVITY_RANGES,
  hasActiveFilter,
  KNOWN_ACTIONS,
  parseActivityUrl,
  EMPTY_VIEW,
  STATUS_VARIANT,
  type ActivityView,
} from '../activity/activityModel'
import type { CloudflareTabProps } from '../tabRegistry'
import { ClipReveal } from '@/components/ui/ClipReveal'

const RANGES = ACTIVITY_RANGES

const toIso = (local: string) =>
  local ? new Date(local).toISOString() : undefined

function Row({
  item,
  onOpen,
}: Readonly<{ item: ActivityItem; onOpen: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const key = actionKey(item.action)
  const failed = item.status === 'failed'
  return (
    <li className="rounded-lg hover:bg-accent/40">
      <button
        type="button"
        onClick={onOpen}
        className="flex w-full flex-col gap-1 rounded-lg px-3 py-2 text-left focus-visible:outline-2 focus-visible:outline-ring sm:flex-row sm:flex-wrap sm:items-center sm:gap-x-3 sm:gap-y-1"
      >
        <span className="flex min-w-0 items-center gap-3 sm:contents">
          <span
            role="img"
            aria-label={t(`activity.status.${item.status}`)}
            className={`size-2 shrink-0 rounded-full bg-current sm:order-1 ${failed ? 'text-tone-danger' : item.status === 'partial' ? 'text-tone-warning' : 'text-tone-success'}`}
          />
          <span
            className="min-w-0 flex-1 break-words text-sm sm:order-3 sm:truncate"
            title={key ? t(`activity.action.${key}`) : item.action}
          >
            {key ? t(`activity.action.${key}`) : item.action}
          </span>
          <Badge
            variant={STATUS_VARIANT[item.status] ?? 'muted'}
            className="shrink-0 sm:order-5"
          >
            {t(`activity.status.${item.status}`)}
          </Badge>
        </span>
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1 pl-5 sm:contents">
          <span className="text-xs text-muted-foreground sm:order-2 sm:w-40 sm:shrink-0">
            {formatDateTime(item.at)}
          </span>
          {item.target ? (
            <Badge variant="muted" className="font-mono sm:order-4">
              {item.target}
            </Badge>
          ) : null}
          <span className="min-w-0 truncate text-xs text-muted-foreground sm:order-6 sm:w-28">
            <ClipReveal text={actorLabel(item.actor.name)} />
            {actorLabel(item.actor.name)}
          </span>
        </span>
      </button>
    </li>
  )
}

export default function ActivityTab({ onSelectTab }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const { t: tc } = useTranslation('common')
  // Deep links restore the filters; every change writes them back to the URL.
  const [view, setView] = useState<ActivityView>(() =>
    parseActivityUrl(window.location.search),
  )
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const { area, range } = view
  const patch = (p: Partial<ActivityView>) => setView((v) => ({ ...v, ...p }))
  useEffect(() => {
    const next = activityUrlSearch(window.location.search, view)
    if (next !== window.location.search) {
      window.history.replaceState(
        window.history.state,
        '',
        `${window.location.pathname}${next}${window.location.hash}`,
      )
    }
  }, [view])
  const [seen, setSeen] = useState<string[]>([])
  const [open, setOpen] = useState<ActivityItem | null>(null)

  // Resolved when the range changes so "last 24h" stays stable between renders.
  const since = useMemo(
    () => (range === 'custom' ? undefined : sinceForRange(range)),
    [range],
  )
  const actionLabel = (code: string) => {
    const key = actionKey(code)
    return key ? t(`activity.action.${key}`) : code
  }
  const canSeeBy = useCloudflareCan('edge.write')
  const { pageMax, savedMax } = useActivityLimits()
  const zones = useCloudflareZones(true)
  const filter = {
    areas: area ? [area] : [],
    actor: '',
    zone: view.zone,
    action: view.action,
    by: view.by,
    result: view.result || undefined,
    since: range === 'custom' ? toIso(from) : since,
    until: range === 'custom' ? toIso(to) : undefined,
  }
  const rangeInvalid = isRangeInverted(filter)
  const q = useCloudflareActivity(filter, pageMax, !rangeInvalid)
  const rows = useMemo(
    () => q.data?.pages.flatMap((p) => p.items) ?? [],
    [q.data],
  )
  const lastPage = q.data?.pages[q.data.pages.length - 1]
  const cfNote =
    lastPage?.sources.cloudflare && lastPage.sources.cloudflare !== 'ok'
      ? lastPage.sources.cloudflare
      : ''
  const [exporting, setExporting] = useState(false)
  const runExport = (format: ExportFormat) => {
    if (rangeInvalid) return
    setExporting(true)
    exportActivity(filter, format)
      .then(({ blob, reason }) => {
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = `cloudflare-activity.${format}`
        a.click()
        URL.revokeObjectURL(url)
        if (reason)
          toast.add({
            type: 'warning',
            title: t(
              reason === 'scan_cap'
                ? 'activity.truncatedScan'
                : 'activity.truncated',
            ),
          })
      })
      .catch((e: Error) => toast.add({ type: 'error', title: e.message }))
      .finally(() => setExporting(false))
  }

  // Actors accumulate so picking one does not hide the others.
  const fresh = actorsOf(rows).filter((n) => !seen.includes(n))
  if (fresh.length > 0) setSeen([...seen, ...fresh].sort())

  const clearFilters = () => {
    setView(EMPTY_VIEW)
  }

  if (isActivityAbsent(q.error)) return null
  const icon = <CheckCheckGlassIcon className="size-6" />
  return (
    <ZonePickerLayout
      picker={
        <ZonePicker
          allowAll
          zones={zones.data?.zones ?? []}
          value={view.zone}
          onChange={(zone) => patch({ zone })}
        />
      }
    >
      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={t('activity.area')}
          className="flex flex-wrap gap-1"
        >
          {(['', ...ACTIVITY_AREAS] as const).map((a) => (
            <Button
              key={a || 'all'}
              type="button"
              size="sm"
              variant={area === a ? 'default' : 'ghost'}
              aria-pressed={area === a}
              onClick={() => patch({ area: a })}
            >
              {t(`activity.areas.${a || 'all'}`)}
            </Button>
          ))}
        </div>
        <div
          role="group"
          aria-label={t('activity.range')}
          className="flex gap-1"
        >
          {RANGES.map((r) => (
            <Button
              key={r}
              type="button"
              size="sm"
              variant={range === r ? 'default' : 'ghost'}
              aria-pressed={range === r}
              onClick={() => patch({ range: r })}
            >
              {t(`activity.ranges.${r}`)}
            </Button>
          ))}
        </div>
        <ChipSelect
          label={t('activity.filters.action')}
          value={view.action}
          options={KNOWN_ACTIONS.map((c) => ({
            value: c,
            label: actionLabel(c),
          }))}
          onChange={(action) => patch({ action })}
        />
        {canSeeBy ? (
          <ChipSelect
            label={t('activity.filters.by')}
            value={view.by}
            options={[...new Set([...seen, ...(view.by ? [view.by] : [])])].map(
              (n) => ({ value: n, label: n }),
            )}
            onChange={(by) => patch({ by })}
          />
        ) : null}
        <ResultChips
          value={view.result}
          onChange={(result) => patch({ result })}
        />
        {hasActiveFilter(view) ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={clearFilters}
          >
            {t('activity.filters.clear')}
          </Button>
        ) : null}
        <div className="ml-auto flex gap-2">
          <SavedFilters
            view={view}
            savedMax={savedMax}
            onApply={(v) => setView(v)}
          />
          <ExportMenu busy={exporting} onExport={runExport} />
        </div>
        {range === 'custom' ? (
          <>
            <Input
              type="datetime-local"
              aria-label={t('activity.from')}
              value={from}
              onChange={(e) => setFrom(e.target.value)}
              className="w-auto"
            />
            <Input
              type="datetime-local"
              aria-label={t('activity.to')}
              value={to}
              onChange={(e) => setTo(e.target.value)}
              className="w-auto"
            />
          </>
        ) : null}
      </div>
      {rangeInvalid ? (
        <p role="alert" className="text-xs text-tone-danger-fg">
          {t('activity.rangeInvalid')}
        </p>
      ) : null}
      {cfNote ? (
        <p className="text-xs text-muted-foreground">
          {t(`activity.cfNote.${cfNote}`, {
            defaultValue: t('activity.cfNote.unavailable'),
          })}
        </p>
      ) : null}
      {rangeInvalid ? null : q.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : q.isError ? (
        <EmptyState
          kind="error"
          icon={icon}
          title={t('activity.loadError')}
          description={q.error.message}
          action={
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                void q.refetch()
              }}
            >
              {tc('routeError.unreachable.retry')}
            </Button>
          }
        />
      ) : rows.length === 0 && hasActiveFilter(view) ? (
        <EmptyState
          icon={icon}
          title={t('activity.filters.noMatches')}
          description={t('activity.filters.noMatchesBody')}
          action={
            <Button type="button" size="sm" onClick={clearFilters}>
              {t('activity.filters.clear')}
            </Button>
          }
        />
      ) : rows.length === 0 ? (
        <EmptyState
          icon={icon}
          title={t('activity.emptyTitle')}
          description={t('activity.emptyBody')}
        />
      ) : (
        <>
          <ul
            aria-label={t('tabs.activity')}
            className="grid gap-0.5 rounded-xl bg-muted/40 p-1.5"
          >
            {rows.map((e) => (
              <Row key={e.id} item={e} onOpen={() => setOpen(e)} />
            ))}
          </ul>
          {q.hasNextPage ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="w-fit"
              disabled={q.isFetchingNextPage}
              onClick={() => void q.fetchNextPage()}
            >
              {t('activity.loadMore')}
            </Button>
          ) : null}
        </>
      )}
      {open ? (
        <ActivitySheet
          item={open}
          onClose={() => setOpen(null)}
          onOpenTab={onSelectTab}
        />
      ) : null}
    </ZonePickerLayout>
  )
}

// ref: 0b366bf258ab
