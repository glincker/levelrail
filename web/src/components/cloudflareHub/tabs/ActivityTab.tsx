import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { sinceForRange, type AuditRange } from '../../../queries/auditLog'
import {
  ACTIVITY_AREAS,
  exportActivityCsv,
  isActivityAbsent,
  useCloudflareActivity,
  type ActivityArea,
  type ActivityItem,
} from '../../../queries/cloudflareActivity'
import { ActivitySheet } from '../activity/ActivitySheet'
import { actionKey, actorsOf, STATUS_VARIANT } from '../activity/activityModel'
import type { CloudflareTabProps } from '../tabRegistry'

type Range = Extract<AuditRange, '1h' | '24h' | '7d'> | 'custom'
const RANGES: readonly Range[] = ['1h', '24h', '7d', 'custom']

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
        className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 rounded-lg px-3 py-2 text-left focus-visible:outline-2 focus-visible:outline-ring"
      >
        <span
          role="img"
          aria-label={t(`activity.status.${item.status}`)}
          className={`size-2 shrink-0 rounded-full bg-current ${failed ? 'text-tone-danger' : item.status === 'partial' ? 'text-tone-warning' : 'text-tone-success'}`}
        />
        <span className="w-40 shrink-0 text-xs text-muted-foreground">
          {formatDateTime(item.at)}
        </span>
        <span className="min-w-0 flex-1 truncate text-sm">
          {key ? t(`activity.action.${key}`) : item.action}
        </span>
        {item.target ? (
          <Badge variant="muted" className="font-mono">
            {item.target}
          </Badge>
        ) : null}
        <Badge variant={STATUS_VARIANT[item.status] ?? 'muted'}>
          {t(`activity.status.${item.status}`)}
        </Badge>
        <span className="w-28 truncate text-xs text-muted-foreground">
          {item.actor.name}
        </span>
      </button>
    </li>
  )
}

export default function ActivityTab({ onSelectTab }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const [area, setArea] = useState<ActivityArea | ''>('')
  const [actor, setActor] = useState('')
  const [range, setRange] = useState<Range>('24h')
  const [since, setSince] = useState<string | undefined>(() =>
    sinceForRange('24h'),
  )
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [seen, setSeen] = useState<string[]>([])
  const [open, setOpen] = useState<ActivityItem | null>(null)

  const filter = {
    areas: area ? [area] : [],
    actor,
    since: range === 'custom' ? toIso(from) : since,
    until: range === 'custom' ? toIso(to) : undefined,
  }
  const q = useCloudflareActivity(filter)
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
  const exportCsv = () => {
    setExporting(true)
    exportActivityCsv(filter)
      .then(({ blob, truncated }) => {
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = 'cloudflare-activity.csv'
        a.click()
        URL.revokeObjectURL(url)
        if (truncated)
          toast.add({ type: 'warning', title: t('activity.truncated') })
      })
      .catch((e: Error) => toast.add({ type: 'error', title: e.message }))
      .finally(() => setExporting(false))
  }

  // Actors accumulate so picking one does not hide the others.
  const fresh = actorsOf(rows).filter((n) => !seen.includes(n))
  if (fresh.length > 0) setSeen([...seen, ...fresh].sort())

  const pickRange = (r: Range) => {
    setRange(r)
    if (r !== 'custom') setSince(sinceForRange(r))
  }

  if (isActivityAbsent(q.error)) return null
  const icon = <CheckCheckGlassIcon className="size-6" />
  return (
    <div className="grid gap-2">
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
              onClick={() => setArea(a)}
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
              onClick={() => pickRange(r)}
            >
              {t(`activity.ranges.${r}`)}
            </Button>
          ))}
        </div>
        <Input
          type="search"
          list="cf-activity-actors"
          aria-label={t('activity.actor')}
          placeholder={t('activity.actor')}
          value={actor}
          onChange={(e) => setActor(e.target.value)}
          className="w-44"
        />
        <datalist id="cf-activity-actors">
          {seen.map((a) => (
            <option key={a} value={a} />
          ))}
        </datalist>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={exporting}
          onClick={exportCsv}
        >
          {t('activity.export')}
        </Button>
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
      {cfNote ? (
        <p className="text-xs text-muted-foreground">
          {t(`activity.cfNote.${cfNote}`, {
            defaultValue: t('activity.cfNote.unavailable'),
          })}
        </p>
      ) : null}
      {q.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : q.isError ? (
        <EmptyState
          kind="error"
          icon={icon}
          title={t('activity.loadError')}
          description={q.error.message}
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
    </div>
  )
}

// ref: 0b366bf258ab
