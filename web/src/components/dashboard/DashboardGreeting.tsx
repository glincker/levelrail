import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon, SunGlassIcon, ZapGlassIcon } from '@thesvg/ui-react'
import { Display } from '@/components/ui/typography'
import { cn } from '@/lib/utils'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import {
  dayPart,
  greetingName,
  type Weather,
} from '../../lib/dashboardGreeting'
import { sessionQueryOptions } from '../../queries/security'
import { NamePrompt } from './NamePrompt'
import { useFleetHeadline } from './useFleetHeadline'

const MINUTE_MS = 60_000

const WEATHER = {
  clear: {
    Icon: SunGlassIcon,
    box: 'bg-tone-success/15 text-tone-success',
    motion: 'motion-safe:animate-[spin_24s_linear_infinite]',
  },
  cloudy: {
    Icon: CloudGlassIcon,
    box: 'bg-tone-warning/15 text-tone-warning',
    motion: 'motion-safe:animate-[pulse_5s_ease-in-out_infinite]',
  },
  stormy: {
    Icon: ZapGlassIcon,
    box: 'bg-tone-danger/15 text-tone-danger',
    motion: 'motion-safe:animate-[pulse_2.5s_ease-in-out_infinite]',
  },
} satisfies Record<Weather, object>

const LINK =
  'rounded-sm font-medium text-foreground underline decoration-state-accent decoration-2 underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring'

/** The dashboard header: a greeting, the fleet's weather and what needs a look. */
export function DashboardGreeting({ actions }: { actions?: ReactNode }) {
  const { t } = useTranslation('dashboard')
  const now = useMinuteNow()
  const session = useQuery(sessionQueryOptions()).data
  const fleet = useFleetHeadline(now)
  const view = fleet.weather ? WEATHER[fleet.weather] : undefined
  const part = dayPart(new Date(now))
  const minutes = Math.floor(Math.max(0, now - fleet.updatedAt) / MINUTE_MS)
  const { summary } = fleet

  const facts: { key: string; node: ReactNode }[] = []
  if (summary && summary.failing > 0)
    facts.push({
      key: 'failing',
      node: (
        <Link to="/apps" search={{ status: 'failing' }} className={LINK}>
          {t('greeting.failing', { count: summary.failing })}
        </Link>
      ),
    })
  if (fleet.diskPercent !== undefined)
    facts.push({
      key: 'disk',
      node: (
        <Link to="/storage" search={{ drawer: 'cleanup' }} className={LINK}>
          {t('greeting.disk', { percent: fleet.diskPercent })}
        </Link>
      ),
    })
  if (fleet.backups > 0)
    facts.push({
      key: 'backups',
      node: (
        <Link to="/backups" className={LINK}>
          {t('greeting.backups', { count: fleet.backups })}
        </Link>
      ),
    })
  if (fleet.top)
    facts.push({
      key: 'top',
      node: (
        <>
          <Link to={fleet.top.href} className={LINK}>
            {fleet.top.title}
          </Link>
          {fleet.more > 0
            ? ` ${t('greeting.more', { count: fleet.more })}`
            : null}
        </>
      ),
    })
  if (summary && summary.total > 0)
    facts.push({
      key: 'running',
      node: t('greeting.running', {
        running: summary.running,
        count: summary.total,
      }),
    })
  if (fleet.deploysToday > 0)
    facts.push({
      key: 'deploys',
      node: t('greeting.deploys', { count: fleet.deploysToday }),
    })

  return (
    <header className="py-2">
      <div className="flex flex-wrap items-start gap-4">
        {view ? (
          <span
            role="img"
            aria-label={t(`greeting.weather.${fleet.weather ?? 'clear'}`)}
            title={t(`greeting.weather.${fleet.weather ?? 'clear'}`)}
            className={cn(
              'flex size-12 shrink-0 items-center justify-center rounded-xl',
              view.box,
            )}
          >
            <view.Icon
              aria-hidden="true"
              className={cn('size-8', view.motion)}
            />
          </span>
        ) : null}
        <div className="min-w-0 flex-1 basis-56 space-y-1.5">
          <Display as="h1" size="greeting" className="min-w-0 break-words">
            {session
              ? t(`greeting.${part}`, {
                  name: greetingName(session.display_name, session.username),
                })
              : t(`greeting.${part}Plain`)}
          </Display>
          {view ? (
            <p className="text-sm font-medium text-muted-foreground">
              {t(`greeting.weather.${fleet.weather ?? 'clear'}`)}
            </p>
          ) : null}
          {facts.length > 0 ? (
            <ul className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
              {facts.map((fact, i) => (
                <li key={fact.key} className="min-w-0 break-words">
                  {fact.node}
                  {i < facts.length - 1 ? (
                    <span aria-hidden="true" className="ml-2">
                      ·
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : null}
          {fleet.updatedAt > 0 ? (
            <p className="text-xs text-muted-foreground">
              {minutes === 0
                ? t('greeting.updatedNow')
                : t('greeting.updatedAgo', { count: minutes })}
            </p>
          ) : null}
        </div>
        {actions ? <div className="shrink-0">{actions}</div> : null}
      </div>
      {session && !session.display_name ? (
        <div className="mt-4 pt-1">
          <NamePrompt />
        </div>
      ) : null}
    </header>
  )
}
