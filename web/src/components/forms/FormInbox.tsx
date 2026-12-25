import { lazy, Suspense, useCallback, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  BanGlassIcon,
  DownloadGlassIcon,
  InboxGlassIcon,
  SearchGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { RelativeTime } from '../kit/RelativeTime'
import {
  exportUrl,
  useFormActions,
  useFormInbox,
  type FormSubmission,
  type SpamFilter,
} from '../../queries/forms'

const FormInboxBulkBar = lazy(() => import('./FormInboxBulkBar'))

const FILTERS: SpamFilter[] = ['inbox', 'spam', 'all']
const ROW_ESTIMATE = 96
const SHOWN_FIELDS = 5

function SubmissionRow({
  s,
  selected,
  onSelect,
  onSpam,
  onRemove,
}: {
  s: FormSubmission
  selected: boolean
  onSelect: (id: number, on: boolean) => void
  onSpam: (s: FormSubmission) => void
  onRemove: (s: FormSubmission) => void
}) {
  const { t } = useTranslation('forms')
  const entries = Object.entries(s.fields)
  return (
    <div className="flex items-start gap-3 border-b border-border px-4 py-3">
      <Checkbox
        className="mt-0.5"
        aria-label={t('inbox.bulk.select', {
          id: s.id,
          time: formatDateTime(new Date(s.created_at)),
        })}
        checked={selected}
        onCheckedChange={(on) => onSelect(s.id, on)}
      />
      <dl className="min-w-0 flex-1 space-y-0.5 text-sm">
        {entries.slice(0, SHOWN_FIELDS).map(([k, v]) => (
          <div key={k} className="flex gap-2">
            <dt className="shrink-0 text-muted-foreground">{k}</dt>
            <dd className="min-w-0 break-words">{v}</dd>
          </div>
        ))}
        {entries.length > SHOWN_FIELDS && (
          <p className="text-xs text-muted-foreground">
            +{entries.length - SHOWN_FIELDS}
          </p>
        )}
      </dl>
      <div className="flex shrink-0 flex-col items-end gap-1.5">
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          {s.test && <Badge variant="outline">{t('inbox.testBadge')}</Badge>}
          {s.spam && (
            <Badge variant="warning">
              {s.spam_reason
                ? t(`inbox.reason.${s.spam_reason}`, {
                    defaultValue: t('inbox.spamBadge'),
                  })
                : t('inbox.spamBadge')}
            </Badge>
          )}
          <RelativeTime at={s.created_at} />
        </div>
        <div className="flex gap-1">
          <Button
            writeAction
            variant="ghost"
            size="xs"
            onClick={() => onSpam(s)}
          >
            <BanGlassIcon size="1.4em" />
            {s.spam ? t('inbox.markNotSpam') : t('inbox.markSpam')}
          </Button>
          <Button
            writeAction
            variant="ghost"
            size="xs"
            aria-label={t('inbox.remove')}
            onClick={() => onRemove(s)}
          >
            <TrashGlassIcon size="1.4em" />
          </Button>
        </div>
      </div>
    </div>
  )
}

export function FormInbox({ app, form }: { app: string; form: string }) {
  const { t } = useTranslation('forms')
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState<SpamFilter>('inbox')
  const inbox = useFormInbox(app, form, q, filter)
  const { setSpam } = useFormActions(app)
  // A tick only counts for the form, search and filter it was made under.
  const scope = JSON.stringify([app, form, q, filter])
  const [picked, setPicked] = useState({ scope, ids: new Set<number>() })
  const [deleteId, setDeleteId] = useState<number | null>(null)
  const parentRef = useRef<HTMLDivElement>(null)

  const rows = useMemo(
    () => inbox.data?.pages.flatMap((p) => p.submissions) ?? [],
    [inbox.data],
  )
  const selected = rows.filter(
    (r) => picked.scope === scope && picked.ids.has(r.id),
  )
  const selectedIds = new Set(selected.map((r) => r.id))
  const rowDelete = rows.find((r) => r.id === deleteId) ?? null
  // A question about a row that left the list must not reopen when it returns.
  if (deleteId !== null && !rowDelete) setDeleteId(null)
  // Drop ticks on rows that are gone or filtered out, so they never come back.
  if (picked.ids.size > selectedIds.size) {
    setPicked({ scope, ids: selectedIds })
  }
  const select = (ids: Iterable<number>) =>
    setPicked({ scope, ids: new Set(ids) })
  const toggleSelect = (id: number, on: boolean) => {
    const next = new Set(selectedIds)
    if (on) next.add(id)
    else next.delete(id)
    select(next)
  }
  const settle = useCallback((gone: number[]) => {
    setPicked((p) => ({
      scope: p.scope,
      ids: new Set([...p.ids].filter((id) => !gone.includes(id))),
    }))
  }, [])

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_ESTIMATE,
    overscan: 6,
  })

  const fail = () =>
    toast.add({ title: t('inbox.actionFailed'), type: 'error' })
  const toggleSpam = (s: FormSubmission) =>
    setSpam.mutate({ form, id: s.id, spam: !s.spam }, { onError: fail })
  const remove = (s: FormSubmission) => setDeleteId(s.id)

  return (
    <section aria-label={t('inbox.title')} className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1">
          <SearchGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={q}
            onChange={(e) => {
              setQ(e.target.value)
              setDeleteId(null)
            }}
            placeholder={t('inbox.search')}
            aria-label={t('inbox.search')}
            className="pl-8"
          />
        </div>
        <div role="group" aria-label={t('inbox.title')} className="flex gap-1">
          {FILTERS.map((f) => (
            <Button
              key={f}
              size="sm"
              variant={filter === f ? 'secondary' : 'ghost'}
              aria-pressed={filter === f}
              onClick={() => {
                setFilter(f)
                setDeleteId(null)
              }}
            >
              {t(
                f === 'all'
                  ? 'inbox.filterAll'
                  : f === 'inbox'
                    ? 'inbox.filterInbox'
                    : 'inbox.filterSpam',
              )}
            </Button>
          ))}
        </div>
        <a
          href={exportUrl(app, form, q, filter)}
          download
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          <DownloadGlassIcon size="1.4em" />
          {t('inbox.export')}
        </a>
      </div>

      {inbox.isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('inbox.loading')}
        </p>
      )}
      {inbox.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t('inbox.loadError')}
        </p>
      )}
      {inbox.isSuccess && rows.length === 0 && (
        <EmptyState
          compact
          icon={<InboxGlassIcon className="size-6" />}
          title={t(
            q || filter !== 'inbox' ? 'inbox.noMatchTitle' : 'inbox.emptyTitle',
          )}
          description={t(
            q || filter !== 'inbox'
              ? 'inbox.noMatchDescription'
              : 'inbox.emptyDescription',
          )}
        />
      )}
      <Suspense fallback={null}>
        <FormInboxBulkBar
          app={app}
          form={form}
          shown={rows.length}
          selected={selected}
          more={inbox.hasNextPage}
          exportHref={exportUrl(app, form, q, 'all')}
          rowDelete={rowDelete}
          onRowDeleteClose={() => setDeleteId(null)}
          onSelectAll={(on) => select(on ? rows.map((r) => r.id) : [])}
          onSettled={settle}
        />
      </Suspense>
      {rows.length > 0 && (
        <div
          ref={parentRef}
          className="max-h-[32rem] overflow-auto rounded-lg border border-border bg-card"
        >
          <div
            className="relative w-full"
            style={{ height: virtualizer.getTotalSize() }}
          >
            {virtualizer.getVirtualItems().map((v) => {
              const s = rows[v.index]
              if (!s) return null
              return (
                <div
                  key={s.id}
                  data-index={v.index}
                  ref={virtualizer.measureElement}
                  className="absolute top-0 left-0 w-full"
                  style={{ transform: `translateY(${v.start}px)` }}
                >
                  <SubmissionRow
                    s={s}
                    selected={selectedIds.has(s.id)}
                    onSelect={toggleSelect}
                    onSpam={toggleSpam}
                    onRemove={remove}
                  />
                </div>
              )
            })}
          </div>
        </div>
      )}
      {inbox.hasNextPage && (
        <Button
          variant="outline"
          size="sm"
          disabled={inbox.isFetchingNextPage}
          onClick={() => {
            select([])
            void inbox.fetchNextPage()
          }}
        >
          {t('inbox.loadMore')}
        </Button>
      )}
    </section>
  )
}
