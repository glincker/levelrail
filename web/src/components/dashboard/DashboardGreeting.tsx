import { lazy, Suspense, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Display } from '@/components/ui/typography'
import { useDashboardLayout } from '../../hooks/useDashboardLayout'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import { statusBucket } from '../../lib/appsListView'
import { dayPart, greetingName } from '../../lib/dashboardGreeting'
import { useDatabases } from '../../queries/databases'
import { useNodeListOptional } from '../../queries/nodes'
import { sessionQueryOptions } from '../../queries/security'
import { nodeLevel } from '../homelab/homelabModel'
import { NamePrompt } from './NamePrompt'
import { RailProblem } from './RailProblem'
import { ScopeIndicator } from './ScopeIndicator'
import { UpdateChip } from './UpdateChip'
import { useFleetHeadline } from './useFleetHeadline'

// Its icons would not fit the dashboard route's size budget.
const SkyMark = lazy(() =>
  import('./SkyMark').then((m) => ({ default: m.SkyMark })),
)

const MINUTE_MS = 60_000

// One crisp pixel of depth everywhere, plus a wide accent glow that only dark surfaces can carry.
const HEADING =
  'min-w-0 text-[1.625rem] leading-8 font-bold tracking-[-0.025em] break-words [text-shadow:0_1px_0_oklch(0_0_0/18%)] dark:[text-shadow:0_1px_0_oklch(0_0_0/70%),0_4px_22px_color-mix(in_oklab,var(--glinr-accent-solid)_38%,transparent)] contrast-more:[text-shadow:none] dark:contrast-more:[text-shadow:none]'

// Stands in for the name while translating, so each language keeps its own word order around it.
const NAME_SLOT = '\uE000'

/** What is up right now, by kind; a kind with nothing healthy is left out. */
function useRunningCounts(runningApps = 0) {
  const databases = useDatabases().data ?? []
  const nodes = useNodeListOptional().data ?? []
  return [
    { kind: 'apps', to: '/apps', count: runningApps },
    {
      kind: 'databases',
      to: '/databases',
      count: databases.filter((d) => statusBucket(d) === 'running').length,
    },
    {
      kind: 'servers',
      to: '/nodes',
      // A cordoned server is still online.
      count: nodes.filter((n) => ['ok', 'warning'].includes(nodeLevel(n)))
        .length,
    },
  ].filter((c) => c.count > 0) as {
    kind: 'apps' | 'databases' | 'servers'
    to: '/apps' | '/databases' | '/nodes'
    count: number
  }[]
}

/** The dashboard header: a greeting, what is running, the one thing to fix and the action dock. */
export function DashboardGreeting({
  actions,
  firstRun = false,
}: {
  actions?: ReactNode
  firstRun?: boolean
}) {
  const { t } = useTranslation('dashboard')
  const now = useMinuteNow()
  const session = useQuery(sessionQueryOptions()).data
  const fleet = useFleetHeadline(now)
  const counts = useRunningCounts(fleet.summary?.running)
  const { heroHidden } = useDashboardLayout()
  const part = dayPart(new Date(now))
  const minutes = Math.floor(Math.max(0, now - fleet.updatedAt) / MINUTE_MS)
  const name = session
    ? greetingName(session.display_name, session.username)
    : ''
  const [before, after = ''] = name
    ? t(`greeting.${part}`, { name: NAME_SLOT }).split(NAME_SLOT)
    : [t(`greeting.${part}Plain`)]

  if (heroHidden('hero'))
    return (
      <header className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <h1 className="sr-only">{`${before}${name}${after}`}</h1>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3">
          <RailProblem quiet />
          <UpdateChip />
          <ScopeIndicator />
        </div>
        {actions}
      </header>
    )

  const counted = !heroHidden('track') && counts.length > 0

  const facts = [
    fleet.deploysToday > 0 &&
      t('greeting.deploys', { count: fleet.deploysToday }),
    fleet.updatedAt > 0 &&
      (minutes === 0
        ? t('greeting.updatedNow')
        : t('greeting.updatedAgo', { count: minutes })),
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <header className="space-y-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <Suspense fallback={<span className="block size-13 shrink-0" />}>
          <SkyMark part={part} />
        </Suspense>
        <div className="min-w-0 flex-1 basis-48 sm:basis-72">
          <Display as="h1" className={HEADING}>
            {before}
            {name ? (
              <span className="text-(--glinr-accent-fg)">{name}</span>
            ) : null}
            {after}
          </Display>
          <div className="flex min-h-5 flex-wrap items-center gap-x-3 text-sm leading-5 text-muted-foreground">
            {firstRun ? t('greeting.firstRun') : facts}
            <UpdateChip />
            <ScopeIndicator />
          </div>
        </div>
        {actions}
      </div>
      <div className="space-y-1.5">
        {counted ? (
          <ul
            aria-label={t('runningSummary.label')}
            className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm font-medium"
          >
            {counts.map((c, i) => (
              <li key={c.kind} className="flex items-center gap-1.5">
                {i === 0 ? (
                  <CircleCheckGlassIcon
                    aria-hidden="true"
                    className="size-5 shrink-0 text-tone-success"
                  />
                ) : null}
                <Link
                  to={c.to}
                  className="rounded-sm outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {t(`runningSummary.${c.kind}`, { count: c.count })}
                </Link>
              </li>
            ))}
          </ul>
        ) : null}
        <RailProblem summary={fleet.summary} counted={counted} />
      </div>
      {session && !session.display_name ? <NamePrompt /> : null}
    </header>
  )
}

// ref: 4bf3479746a1
