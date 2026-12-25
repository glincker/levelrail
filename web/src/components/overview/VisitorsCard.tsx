import { Summary } from '@/components/ui/summary'
import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { UsersGlassIcon } from '@thesvg/ui-react'
import { Sparkline } from '@/components/kit'
import { Button, buttonVariants } from '@/components/ui/button'
import { formatDate } from '../../lib/format'
import { VisitorsExportButton } from '../trafficDetail/VisitorsSection'
import {
  isVisitorsUnavailable,
  useAppVisitors,
  type AppVisitors,
  type VisitorCount,
  type VisitorsWindow,
} from '../../queries/appVisitors'
import {
  STATUS_CLASSES,
  STATUS_TEXT_TONE as STATUS_TONE,
  isPartialData,
  otherTrafficCounts,
  statusPercent,
  trendValues,
  type TrendMode,
} from '../../lib/visitorsView'
import { ClipReveal } from '@/components/ui/ClipReveal'

const WINDOWS: VisitorsWindow[] = ['1h', '24h', '7d', '30d']
const TOP_LIMIT = 5

function TopList({ title, rows }: { title: string; rows: VisitorCount[] }) {
  const { t } = useTranslation('common')
  return (
    <div className="min-w-0">
      <h4 className="mb-1 text-xs font-medium text-muted-foreground">
        {title}
      </h4>
      {rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('visitors.none')}</p>
      ) : (
        <ul className="space-y-0.5 text-xs">
          {rows.slice(0, TOP_LIMIT).map((r) => (
            <li key={r.label} className="flex justify-between gap-2">
              <span className="truncate font-mono">
                <ClipReveal text={r.label} />
                {r.label}
              </span>
              <span className="tabular-nums text-muted-foreground">
                {r.count}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function VisitorsBody({
  data,
  emptyAction,
}: {
  data: AppVisitors
  emptyAction?: ReactNode
}) {
  const { t } = useTranslation('common')
  const [trend, setTrend] = useState<TrendMode>('humans')
  const partial = isPartialData(data)
  const others = otherTrafficCounts(data)

  if (data.requests === 0) {
    return (
      <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
        <span>{t('visitors.empty')}</span>
        {emptyAction}
      </div>
    )
  }
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <div>
          <p
            className="text-xs text-muted-foreground"
            title={t('visitors.visitorsHint', { period: data.salt_period })}
          >
            {t('visitors.people')}
          </p>
          <p className="text-xl font-semibold tabular-nums">{data.visitors}</p>
        </div>
        {data.sessions !== undefined ? (
          <div>
            <p
              className="text-xs text-muted-foreground"
              title={t('visitors.sessionsHint')}
            >
              {t('visitors.sessions')}
            </p>
            <p className="text-xl font-semibold tabular-nums">
              {data.sessions}
            </p>
          </div>
        ) : null}
        {data.classes ? (
          <div>
            <p className="text-xs text-muted-foreground">
              {t('visitors.pageLoads')}
            </p>
            <p className="text-xl font-semibold tabular-nums">
              {data.classes.page}
            </p>
          </div>
        ) : null}
        <div>
          <p className="text-xs text-muted-foreground">
            {t('visitors.allRequests')}
          </p>
          <p className="text-xl font-semibold tabular-nums">{data.requests}</p>
        </div>
        <div className="flex min-w-24 flex-1 items-center gap-2">
          <div className="min-w-0 flex-1">
            <Sparkline
              values={trendValues(data, trend)}
              tone="accent"
              width="fill"
              height={28}
              ariaLabel={
                trend === 'humans'
                  ? t('visitors.trendHumans')
                  : t('visitors.trend')
              }
            />
          </div>
          <Button
            size="sm"
            variant="ghost"
            aria-pressed={trend === 'all'}
            onClick={() => setTrend(trend === 'humans' ? 'all' : 'humans')}
          >
            {trend === 'humans'
              ? t('visitors.showAll')
              : t('visitors.showHumans')}
          </Button>
        </div>
        <ul
          aria-label={t('visitors.statusLabel')}
          className="flex gap-3 text-xs tabular-nums"
        >
          {STATUS_CLASSES.map((c) => (
            <li key={c} className={STATUS_TONE[c]}>
              {c} {statusPercent(data.status, c)}%
            </li>
          ))}
        </ul>
      </div>
      {others.length > 0 ? (
        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 text-xs">
          <h4 className="font-medium text-muted-foreground">
            {t('visitors.otherTraffic')}
          </h4>
          <ul className="flex flex-wrap gap-x-3 gap-y-0.5 tabular-nums text-muted-foreground">
            {others.map((o) => (
              <li key={o.key}>
                {t(`visitors.other.${o.key}`)} {o.count}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('visitors.footer')}</p>
      {partial ? (
        <p className="text-xs text-muted-foreground">
          {t('visitors.partial', {
            when: formatDate(data.oldest_record, ''),
          })}
        </p>
      ) : null}
      {data.pages_only === true && data.classes ? (
        <ul
          aria-label={t('visitors.classLabel')}
          className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs tabular-nums text-muted-foreground"
        >
          {(['page', 'api', 'asset', 'bot'] as const).map((c) => (
            <li key={c}>
              {t(`visitors.classes.${c}`)} {data.classes?.[c] ?? 0}
            </li>
          ))}
        </ul>
      ) : null}
      {data.domains.length > 1 ? (
        <div>
          <h4 className="mb-1 text-xs font-medium text-muted-foreground">
            {t('visitors.byDomain')}
          </h4>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            {data.domains.map((d) => (
              <li
                key={d.domain}
                title={t('visitors.domainRow', {
                  requests: d.requests,
                  visitors: d.visitors,
                })}
              >
                <span className="font-mono">{d.domain}</span>{' '}
                <span className="tabular-nums text-muted-foreground">
                  {d.requests} / {d.visitors}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <details className="group">
        <Summary className="flex items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">
          {t('visitors.details')}
        </Summary>
        <div className="mt-2 grid gap-4 sm:grid-cols-2">
          <TopList
            title={t('visitors.topPaths')}
            rows={
              data.pages_only === true ? (data.top_pages ?? []) : data.top_paths
            }
          />
          <TopList
            title={t('visitors.topReferrers')}
            rows={data.top_referrers}
          />
        </div>
      </details>
    </div>
  )
}

export function VisitorsCard({
  appName,
  window: controlled,
  onWindowChange,
}: {
  appName: string
  /** Lets a sibling summary share the selected range. */
  window?: VisitorsWindow
  onWindowChange?: (w: VisitorsWindow) => void
}) {
  const { t } = useTranslation('common')
  const [local, setLocal] = useState<VisitorsWindow>('24h')
  const win = controlled ?? local
  const setWin = onWindowChange ?? setLocal
  const { data, isPending, isError, error, refetch } = useAppVisitors(
    appName,
    win,
  )

  if (isError && isVisitorsUnavailable(error)) return null

  // A failed read is one row with its retry, not a card with controls that cannot work.
  const failed = !isPending && (isError || !data)
  if (failed) {
    return (
      <section
        aria-label={t('visitors.title')}
        className="flex scroll-mt-24 flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-border bg-card px-3 py-2 text-sm text-muted-foreground"
      >
        <h3 className="flex items-center gap-1.5 font-medium text-foreground">
          <UsersGlassIcon size="1.3em" aria-hidden="true" />
          {t('visitors.title')}
        </h3>
        <span>{t('visitors.loadError')}</span>
        <Button size="xs" variant="outline" onClick={() => void refetch()}>
          {t('visitors.retry')}
        </Button>
        <Link
          to="/apps/$name/traffic"
          params={{ name: appName }}
          className="ml-auto text-xs underline-offset-2 hover:text-foreground hover:underline"
        >
          {t('visitors.viewTraffic')}
        </Link>
      </section>
    )
  }

  return (
    <section
      aria-label={t('visitors.title')}
      className="scroll-mt-24 rounded-[var(--glinui-radius-md)] border border-border bg-card p-3"
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-1.5 text-sm font-medium">
          <UsersGlassIcon size="1.3em" aria-hidden="true" />
          {t('visitors.title')}
        </h3>
        <div className="flex items-center gap-2">
          <div
            role="radiogroup"
            aria-label={t('visitors.windowLabel')}
            className="flex gap-1"
          >
            {WINDOWS.map((w) => (
              <Button
                key={w}
                size="sm"
                variant={w === win ? 'secondary' : 'ghost'}
                role="radio"
                aria-checked={w === win}
                onClick={() => setWin(w)}
              >
                {t(`visitors.window.${w}`)}
              </Button>
            ))}
          </div>
          <VisitorsExportButton
            app={appName}
            win={win}
            requests={data?.requests}
          />
          <Link
            to="/apps/$name/traffic"
            params={{ name: appName }}
            className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            {t('visitors.viewTraffic')}
          </Link>
        </div>
      </div>
      {!data ? (
        <div
          aria-hidden="true"
          className="h-10 animate-pulse rounded bg-muted motion-reduce:animate-none"
        />
      ) : (
        <VisitorsBody
          data={data}
          emptyAction={
            <Link
              to="/apps/$name/domains"
              params={{ name: appName }}
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('visitors.emptyAction')}
            </Link>
          }
        />
      )}
    </section>
  )
}
