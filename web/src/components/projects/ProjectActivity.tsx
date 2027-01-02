import { useState, type ReactNode } from 'react'
import { useQueries } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  KeyGlassIcon,
  MaximizeGlassIcon,
  PowerGlassIcon,
  RocketGlassIcon,
  Share2GlassIcon,
  SlidersHorizontalGlassIcon,
  SnowflakeGlassIcon,
  UndoGlassIcon,
  WrenchGlassIcon,
  ClockGlassIcon,
} from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { formatDate, formatDateTime } from '@/lib/formatDate'
import { formatRelativeTime } from '@/lib/relativeTime'
import { pollMs } from '@/lib/pollTier'
import {
  activityMatches,
  groupByDay,
  mergeActivity,
  type ActivityFilter,
} from '@/lib/projectActivity'
import {
  appChangesKeys,
  fetchAppChanges,
  type AppChange,
} from '../../queries/appChanges'
import { limitAppRead } from '../../queries/appFanOut'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Env seeds the window and page size; the API caps the window at 24h.
const WINDOW = String(import.meta.env.VITE_ACTIVITY_WINDOW ?? '24h')
const PAGE = Number(import.meta.env.VITE_ACTIVITY_PAGE) || 50

const KIND_ICON: Record<AppChange['kind'], ReactNode> = {
  deploy: <RocketGlassIcon size="1.2em" />,
  rollback: <UndoGlassIcon size="1.2em" />,
  config: <SlidersHorizontalGlassIcon size="1.2em" />,
  env: <KeyGlassIcon size="1.2em" />,
  secret: <KeyGlassIcon size="1.2em" />,
  domain: <GlobeGlassIcon size="1.2em" />,
  scale: <MaximizeGlassIcon size="1.2em" />,
  loadbalancer: <Share2GlassIcon size="1.2em" />,
  freeze: <SnowflakeGlassIcon size="1.2em" />,
  maintenance: <WrenchGlassIcon size="1.2em" />,
  lifecycle: <PowerGlassIcon size="1.2em" />,
}

export function ProjectActivity({ apps }: Readonly<{ apps: string[] }>) {
  const { t } = useTranslation('projectMove')
  const [filter, setFilter] = useState<ActivityFilter>('all')
  const [shown, setShown] = useState(PAGE)

  const filters: Array<[ActivityFilter, string]> = [
    ['all', t('activityAll')],
    ['deploys', t('activityDeploys')],
    ['config', t('activityConfig')],
  ]

  const results = useQueries({
    queries: apps.map((app) => ({
      queryKey: appChangesKeys.one(app, '', WINDOW),
      queryFn: ({ signal }) =>
        limitAppRead(() => fetchAppChanges(app, '', WINDOW, signal), signal),
      retry: false,
      staleTime: pollMs('steady'),
    })),
  })
  const loading = results.some((r) => r.isLoading)
  const failed = results.length > 0 && results.every((r) => r.isError)
  const changes = results.map((r) => r.data?.changes)

  const rows = mergeActivity(
    apps.map((app, i) => ({ app, changes: changes[i] ?? [] })),
  )
  const filtered = rows.filter((r) => activityMatches(r, filter))
  const days = groupByDay(filtered.slice(0, shown))

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle className="flex items-center gap-2 text-base">
          <ClockGlassIcon className="size-5" />
          {t('activityTitle')}
        </CardTitle>
        <div
          role="group"
          aria-label={t('activityFilter')}
          className="flex gap-1"
        >
          {filters.map(([f, label]) => (
            <Button
              key={f}
              type="button"
              size="sm"
              variant="ghost"
              aria-pressed={filter === f}
              className={
                filter === f
                  ? 'border border-state-accent bg-state-selected text-foreground hover:bg-state-selected'
                  : 'border border-transparent hover:bg-muted/50'
              }
              onClick={() => {
                setFilter(f)
                setShown(PAGE)
              }}
            >
              <span
                aria-hidden="true"
                className={
                  filter === f
                    ? 'size-1.5 rounded-full bg-state-accent'
                    : 'size-1.5 rounded-full bg-state-accent opacity-0'
                }
              />
              {label}
            </Button>
          ))}
        </div>
      </CardHeader>
      <CardContent>
        {failed ? (
          <p role="alert" className="text-sm text-tone-danger">
            {t('activityError')}
          </p>
        ) : loading && rows.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('activityLoading')}
          </p>
        ) : filtered.length === 0 ? (
          <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
            <span>{t('activityEmpty')}</span>
            {apps.length > 0 ? (
              <Link
                to="/apps/$name"
                params={{ name: apps[0] ?? '' }}
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('activityEmptyAction')}
              </Link>
            ) : null}
          </div>
        ) : (
          <div className="space-y-3">
            {days.map((d) => (
              <section key={d.day} aria-label={d.day}>
                <h3 className="mb-1 text-xs font-semibold text-muted-foreground">
                  {formatDate(d.rows[0]?.at)}
                </h3>
                <ul className="divide-y divide-border text-sm">
                  {d.rows.map((r) => (
                    <li
                      key={r.id}
                      className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5"
                    >
                      <span aria-hidden="true">{KIND_ICON[r.kind]}</span>
                      <span className="min-w-0 flex-1 truncate">
                        <ClipReveal text={r.detail} />
                        {r.title}
                        {r.actor ? (
                          <span className="text-muted-foreground">
                            {' '}
                            - {r.actor}
                          </span>
                        ) : null}
                      </span>
                      <Link
                        to="/apps/$name"
                        params={{ name: r.app }}
                        className={cn(
                          'rounded-md border border-border px-2 py-0.5 text-xs',
                          'hover:bg-muted focus-visible:outline focus-visible:outline-2',
                        )}
                      >
                        {r.app}
                      </Link>
                      <time
                        dateTime={r.at}
                        title={formatDateTime(r.at)}
                        className="whitespace-nowrap text-xs text-muted-foreground"
                      >
                        {formatRelativeTime(r.at)}
                      </time>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
            {filtered.length > shown ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setShown((n) => n + PAGE)}
              >
                {t('activityMore')}
              </Button>
            ) : null}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

// ref: 5942482b91b0
