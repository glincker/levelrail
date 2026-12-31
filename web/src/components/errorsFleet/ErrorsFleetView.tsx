import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BugGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useCanWriteSensitive } from '@/hooks/useCanWriteSensitive'
import { useDebouncedValue } from '@/hooks/useDebouncedValue'
import { formatDateTime } from '@/lib/formatDate'
import {
  FLEET_SHOW,
  FLEET_STATUSES,
  FLEET_WINDOWS,
  parseErrorsFleetSearch,
  type ErrorsFleetSearch,
} from '../../lib/errorsFleetSearch'
import {
  useErrorCauses,
  useFleetErrors,
  type ErrorStatusItem,
  type FleetErrorIssue,
} from '../../queries/errorsFleet'
import { projectListQueryOptions } from '../../queries/projects'
import type { ErrorStatus } from '../../types/errorTracking'
import { ErrorCauseCard } from './ErrorCauseCard'

const FleetStatusDialog = lazy(() => import('./FleetStatusDialog'))

const PAGE = 50
const TYPING_DELAY_MS = 300
const ANY = 'any'

const key = (i: FleetErrorIssue) => `${i.app}/${i.fingerprint}`

function changeItems(
  issues: FleetErrorIssue[],
  to: ErrorStatus,
): ErrorStatusItem[] {
  return issues
    .filter((i) => i.status !== to)
    .map((i) => ({
      app: i.app,
      fingerprint: i.fingerprint,
      seen: i.status,
      to,
    }))
}

function Filter({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (v: string) => void
}) {
  return (
    <label className="space-y-1 text-xs text-muted-foreground">
      {label}
      <Select
        value={value}
        onValueChange={(v) => {
          onChange(v ?? '')
        }}
      >
        <SelectTrigger className="w-44">
          <SelectValue>
            {options.find((o) => o.value === value)?.label}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </label>
  )
}

/** ErrorsFleetView is the errors of every readable app, shared causes first. */
export function ErrorsFleetView({
  search,
  onSearch,
}: {
  search: ErrorsFleetSearch
  onSearch: (next: ErrorsFleetSearch) => void
}) {
  const { t } = useTranslation('errorsFleet')
  const update = (patch: Record<string, string>) => {
    onSearch(parseErrorsFleetSearch({ ...search, ...patch }))
  }
  const q = useDebouncedValue(search.q, TYPING_DELAY_MS)
  const app = useDebouncedValue(search.app, TYPING_DELAY_MS)
  const filters = {
    status: search.status,
    sinceHours: search.window,
    only: search.only,
    q,
    app,
    project: search.project,
  }
  const list = useFleetErrors(filters)
  const causes = useErrorCauses(filters)
  const projects = useQuery(projectListQueryOptions())
  const canWrite = useCanWriteSensitive()
  const [change, setChange] = useState<ErrorStatusItem[] | null>(null)
  const issues = list.data?.issues ?? []

  // Ticks belong to one set of filters, so a hidden error is never changed.
  const scope = JSON.stringify(filters)
  const [pick, setPick] = useState({ scope, ids: new Set<string>(), pages: 1 })
  if (pick.scope !== scope) setPick({ scope, ids: new Set(), pages: 1 })
  const ticked = issues.filter((i) => pick.ids.has(key(i)))
  const shown = issues.slice(0, pick.pages * PAGE)
  const tick = (ids: string[], on: boolean) => {
    setPick((p) => {
      const next = new Set(p.ids)
      for (const id of ids) {
        if (on) next.add(id)
        else next.delete(id)
      }
      return { ...p, ids: next }
    })
  }
  const failure = list.error ?? causes.error

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-4">
        <Filter
          label={t('filters.status')}
          value={search.status ?? 'open'}
          options={FLEET_STATUSES.map((s) => ({
            value: s,
            label: t(`filters.${s}`),
          }))}
          onChange={(status) => update({ status })}
        />
        <Filter
          label={t('filters.window')}
          value={search.window ?? ANY}
          options={[
            { value: ANY, label: t('filters.windowDefault') },
            ...FLEET_WINDOWS.map((w) => ({
              value: w,
              label: t(`filters.last${w}`),
            })),
          ]}
          onChange={(window) => update({ window })}
        />
        <Filter
          label={t('filters.show')}
          value={search.only ?? ANY}
          options={[
            { value: ANY, label: t('filters.showAll') },
            ...FLEET_SHOW.map((s) => ({ value: s, label: t(`filters.${s}`) })),
          ]}
          onChange={(only) => update({ only })}
        />
        <Filter
          label={t('filters.project')}
          value={search.project ?? ANY}
          options={[
            { value: ANY, label: t('filters.allProjects') },
            ...(projects.data ?? []).map((p) => ({
              value: p.id,
              label: p.name,
            })),
          ]}
          onChange={(project) =>
            update({ project: project === ANY ? '' : project })
          }
        />
        <label className="flex flex-col gap-1 text-xs text-muted-foreground">
          {t('filters.app')}
          <Input
            value={search.app ?? ''}
            className="w-44"
            onChange={(e) => update({ app: e.target.value })}
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-muted-foreground">
          {t('filters.search')}
          <Input
            type="search"
            value={search.q ?? ''}
            className="w-56"
            onChange={(e) => update({ q: e.target.value })}
          />
        </label>
      </div>

      {failure ? (
        <LoadError
          error={failure}
          onRetry={() => {
            if (list.isError) void list.refetch()
            if (causes.isError) void causes.refetch()
          }}
        />
      ) : null}

      {causes.isPending ? <ListSkeleton rows={2} /> : null}
      {causes.data?.incomplete ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('causes.incomplete')}
        </p>
      ) : null}
      {causes.data?.truncated ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('causes.truncated')}
        </p>
      ) : null}
      {(causes.data?.causes ?? []).map((c) => (
        <ErrorCauseCard
          key={c.id}
          cause={c}
          canWrite={canWrite}
          onChange={(to) => setChange(changeItems(c.issues, to))}
        />
      ))}

      <Card>
        <CardHeader>
          <CardTitle>{t('list.title')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {list.isPending ? <ListSkeleton rows={5} /> : null}
          {list.data && issues.length === 0 ? (
            <EmptyState
              compact
              icon={<BugGlassIcon className="size-5" />}
              title={t('list.emptyTitle')}
              description={t('list.empty')}
            />
          ) : null}
          {canWrite && issues.length > 0 ? (
            <div
              role="group"
              aria-label={t('list.bulk')}
              className="flex flex-wrap items-center gap-2"
            >
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={ticked.length === shown.length}
                  indeterminate={
                    ticked.length > 0 && ticked.length < shown.length
                  }
                  onCheckedChange={(on) => tick(shown.map(key), on)}
                />
                {t('list.selectShown')}
              </label>
              <p role="status" className="text-sm text-muted-foreground">
                {t('list.selected', { selected: ticked.length })}
              </p>
              {ticked.length > 0 ? (
                <div className="ml-auto flex flex-wrap gap-2">
                  {(
                    [
                      ['resolved', 'resolve'],
                      ['ignored', 'ignore'],
                      ['open', 'reopen'],
                    ] as const
                  ).map(([to, label]) => (
                    <Button
                      key={to}
                      type="button"
                      size="sm"
                      variant="outline"
                      writeAction
                      disabled={ticked.every((i) => i.status === to)}
                      onClick={() => setChange(changeItems(ticked, to))}
                    >
                      {t(`list.${label}`)}
                    </Button>
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}
          <ul className="divide-y divide-border">
            {shown.map((i) => (
              <li key={key(i)} className="flex items-start gap-2 py-2 text-sm">
                {canWrite ? (
                  <Checkbox
                    className="mt-1"
                    aria-label={t('list.select', { title: i.title })}
                    checked={pick.ids.has(key(i))}
                    onCheckedChange={(on) => tick([key(i)], on)}
                  />
                ) : null}
                <div className="min-w-0 flex-1">
                  <TruncatedText text={i.title} className="font-medium" />
                  <p className="text-xs text-muted-foreground">
                    <Link
                      to="/apps/$name/errors"
                      params={{ name: i.app }}
                      search={{ issue: i.fingerprint }}
                      className="underline"
                    >
                      {i.app}
                    </Link>
                    {` · ${t('list.lastSeen', {
                      when: formatDateTime(
                        new Date(i.last_seen_ns / 1_000_000),
                      ),
                    })} · ${t('list.count', { count: i.count })}`}
                  </p>
                </div>
                {i.regressed ? (
                  <Badge variant="warning">{t('list.returned')}</Badge>
                ) : null}
                <Badge variant="outline">{t(`filters.${i.status}`)}</Badge>
              </li>
            ))}
          </ul>
          {issues.length > shown.length ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setPick((p) => ({ ...p, pages: p.pages + 1 }))}
            >
              {t('list.showMore')}
            </Button>
          ) : null}
          {list.data?.truncated ? (
            <p className="text-sm text-muted-foreground">
              {t('list.truncated')}
            </p>
          ) : null}
        </CardContent>
      </Card>

      {change && change.length > 0 ? (
        <Suspense fallback={null}>
          <FleetStatusDialog
            items={change}
            chunkSize={causes.data?.max_change}
            onClose={() => {
              setChange(null)
              setPick((p) => ({ ...p, ids: new Set() }))
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: 0238260ec6f0
