import {
  ChevronDownGlassIcon,
  ChevronLeftGlassIcon,
  ChevronRightGlassIcon,
} from '@thesvg/ui-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '@/components/LoadError'
import { costMonthlyUrl, useCostMonthly } from '../../queries/costMonthly'
import { formatMoney } from '../../lib/usageFormat'

function shiftMonth(month: string, offset: number): string {
  const date = new Date(month + '-01T00:00:00Z')
  date.setUTCMonth(date.getUTCMonth() + offset)
  return date.toISOString().slice(0, 7)
}

export function CostMonthlyTable() {
  const { t } = useTranslation('costs')
  const current = new Date().toISOString().slice(0, 7)
  const [month, setMonth] = useState(() => shiftMonth(current, -1))
  const [draft, setDraft] = useState(month)
  const valid = month === draft
  const errorId = useId()
  const { data, isPending, isError, error, refetch } =
    useCostMonthly(month)
  const projects = data?.projects ?? []

  const [compare, setCompare] = useState(false)
  const canCompare =
    valid &&
    month < current &&
    month > '0001-01' &&
    !isError &&
    projects.length > 0
  const comparing = canCompare && compare
  const previousMonth = shiftMonth(month, -1)
  const history = useCostMonthly(previousMonth, comparing)
  const previous =
    comparing &&
    !history.isError &&
    history.data?.month === previousMonth &&
    history.data.currency === data?.currency &&
    history.data.projects?.length
      ? history.data
      : undefined
  const totals = new Map(
    previous?.projects.map((project) => [project.project_id, project.total]),
  )

  function selectMonth(next: string) {
    setDraft(next)
    if (next === current) setCompare(false)
    if (
      /^\d{4}-(0[1-9]|1[0-2])$/.test(next) &&
      next <= current &&
      next >= '0001-01'
    ) {
      setMonth(next)
    }
  }

  return (
    <Card id="monthly" className="scroll-mt-20">
      <CardContent className="space-y-3 pt-4">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="me-auto text-sm font-medium">{t('monthly.title')}</h2>
          <div className="flex min-w-0 items-center gap-1">
            <Button
              type="button"
              size="icon-sm"
              variant="outline"
              aria-label={t('feedback.previousMonth')}
              disabled={month === '0001-01'}
              onClick={() => selectMonth(shiftMonth(month, -1))}
            >
              <ChevronLeftGlassIcon aria-hidden="true" />
            </Button>
            <Input
              type="month"
              value={draft}
              min="0001-01"
              max={current}
              onChange={(e) => selectMonth(e.target.value)}
              aria-label={t('monthly.month')}
              aria-invalid={!valid}
              aria-describedby={valid ? undefined : errorId}
              className="min-w-0 w-44 max-w-full dark:[color-scheme:dark]"
            />
            <Button
              type="button"
              size="icon-sm"
              variant="outline"
              aria-label={t('feedback.nextMonth')}
              disabled={month >= current}
              onClick={() => selectMonth(shiftMonth(month, 1))}
            >
              <ChevronRightGlassIcon aria-hidden="true" />
            </Button>
          </div>
          {canCompare ? (
            <Button
              type="button"
              size="sm"
              variant={compare ? 'secondary' : 'outline'}
              aria-pressed={compare}
              onClick={() => setCompare(!compare)}
            >
              {t('monthly.compare', { month: previousMonth })}
            </Button>
          ) : null}
          {valid ? (
            <Button
              size="sm"
              variant="outline"
              render={<a href={costMonthlyUrl(month, true)} download />}
            >
              {t('monthly.csv')}
            </Button>
          ) : null}
        </div>
        {comparing && !previous ? (
          <div
            role="status"
            className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground"
          >
            {history.isPending ? (
              t('feedback.loading')
            ) : history.isError ? (
              <>
                {t('monthly.error')} ({previousMonth})
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  loading={history.isFetching}
                  onClick={() => void history.refetch()}
                >
                  {t('feedback.retry')}
                </Button>
              </>
            ) : (
              t('summary.noChange')
            )}
          </div>
        ) : null}
        {!valid ? (
          <p id={errorId} className="text-sm text-destructive" role="alert">
            {t('feedback.monthError')}
          </p>
        ) : isPending ? (
          <Skeleton className="h-24 w-full" />
        ) : isError || !data ? (
          <LoadError
            title={t('monthly.error')}
            error={error}
            onRetry={() => void refetch()}
          />
        ) : projects.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('monthly.empty')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table aria-label={t('monthly.title')} className="w-full text-sm">
              <thead>
                <tr className="text-start text-muted-foreground">
                  <th scope="col" className="py-2 text-start font-medium">
                    {t('monthly.project')} / {t('monthly.resource')}
                  </th>
                  <th scope="col" className="py-2 text-right font-medium">
                    {t('monthly.cost')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {projects.map((p) => (
                  <ProjectRows
                    key={p.project_id}
                    p={p}
                    comparing={Boolean(previous)}
                    prior={totals.get(p.project_id)}
                    currency={data.currency}
                  />
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-border font-semibold">
                  <th scope="row" className="pt-3 text-start">
                    {t('feedback.total')}
                  </th>
                  <td className="pt-3 text-right whitespace-nowrap tabular-nums">
                    {formatMoney(data.total, data.currency)}
                    {previous && (
                      <Change
                        total={data.total}
                        prior={previous.total}
                        currency={data.currency}
                      />
                    )}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function Change({
  total,
  prior,
  currency,
}: {
  total: number
  prior?: number
  currency: string
}) {
  const { t } = useTranslation('costs')
  if (prior === undefined)
    return (
      <span className="block text-xs font-normal text-muted-foreground">
        -<span className="sr-only">{t('summary.noChange')}</span>
      </span>
    )
  const delta = Number((total - prior).toFixed(2))
  return (
    <span className="block text-xs font-normal text-muted-foreground">
      <span className="sr-only">{t('table.change')} </span>
      <bdi>
        {delta > 0 ? '+' : ''}
        {formatMoney(delta || 0, currency)}
      </bdi>
    </span>
  )
}

function ProjectRows({
  comparing,
  prior,
  p,
  currency,
}: {
  comparing: boolean
  prior?: number
  p: import('../../queries/costMonthly').CostMonthlyProject
  currency: string
}) {
  const [expanded, setExpanded] = useState(true)
  return (
    <>
      <tr className="border-t border-border bg-muted/40 font-medium">
        <th
          scope="row"
          className="py-2 pr-3 text-left font-medium wrap-anywhere"
        >
          {p.apps?.length ? (
            <button
              type="button"
              className="flex w-full items-center gap-2 rounded-sm text-start focus-visible:ring-2 focus-visible:ring-ring"
              aria-expanded={expanded}
              onClick={() => setExpanded(!expanded)}
            >
              <ChevronDownGlassIcon
                aria-hidden="true"
                className={
                  expanded
                    ? 'size-4 shrink-0'
                    : 'size-4 shrink-0 -rotate-90 rtl:rotate-90'
                }
              />
              <span className="min-w-0 wrap-anywhere">{p.project}</span>
              <span
                aria-hidden="true"
                className="text-xs text-muted-foreground"
              >
                ({p.apps.length})
              </span>
            </button>
          ) : (
            p.project
          )}
        </th>
        <td className="py-2 text-right whitespace-nowrap tabular-nums">
          {formatMoney(p.total, currency)}
          {comparing && (
            <Change total={p.total} prior={prior} currency={currency} />
          )}
        </td>
      </tr>
      {expanded &&
        (p.apps ?? []).map((a) => (
          <tr key={`${a.kind}:${a.name}`} className="text-muted-foreground">
            <td className="py-1.5 ps-6 pe-3 wrap-anywhere">{a.name}</td>
            <td className="py-1.5 text-right whitespace-nowrap tabular-nums">
              {formatMoney(a.total, currency)}
            </td>
          </tr>
        ))}
    </>
  )
}

// ref: c53e906f512f
