import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
} from '@thesvg/ui-react'
import { SkeletonList } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { AppListEntry } from '../../types/appDetail'
import type { AppsSummary } from '../../queries/appPages'
import { buildNextSteps } from '../../lib/dashboardHome'
import { buildProblems, type Problem } from '../../lib/dashboardProblems'
import {
  attentionToSuggestions,
  type ActionSpec,
} from '../../lib/fleetSuggestions'
import {
  deploysPerHour,
  flattenAttempts,
  pickSampleApps,
} from '../../lib/fleetStats'
import {
  showGuideEntryPoints,
  type SetupGuideStepId,
} from '../../lib/setupGuide'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import { useFleetDeploys } from '../../queries/fleetTraffic'
import { useSetupGuide } from '../../queries/setupGuide'
import { useDashboardAttention } from './useDashboardAttention'
import { SAMPLE_APP_CAP } from './FleetTiles'
import { FLOATING_CARD } from './cardStyle'
import { ProblemRow } from './ProblemRow'
import { useSuggestionRunner } from './useSuggestionRunner'

const MAX_SHOWN = 3

export interface SetupNext {
  stepId: SetupGuideStepId
  inProgress: boolean
  href: string
  percent: number | undefined
}

const LINK =
  'text-xs text-muted-foreground hover:text-foreground max-sm:-my-1.5 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center'

function SetupRow({
  setup,
  onRun,
}: {
  setup: SetupNext
  onRun: (spec: ActionSpec) => void
}) {
  const { t } = useTranslation(['dashboard', 'getStarted'])
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl bg-muted/50 p-3">
      <CircleDashedGlassIcon
        aria-hidden="true"
        className="size-8 shrink-0 text-muted-foreground"
      />
      <span className="min-w-0 flex-1 basis-40">
        <span className="block text-sm font-medium break-words text-foreground">
          {t(`getStarted:steps.${setup.stepId}.title`)}
        </span>
        <span className="block text-sm text-muted-foreground">
          {t(`getStarted:steps.${setup.stepId}.what`)}
        </span>
      </span>
      <Button
        size="sm"
        className="ml-auto whitespace-nowrap"
        onClick={() => {
          onRun({ kind: 'path', to: setup.href })
        }}
      >
        {setup.inProgress
          ? t('dashboard:nextSteps.continue')
          : t(`getStarted:steps.${setup.stepId}.cta`)}
      </Button>
    </li>
  )
}

export function NextStepsView({
  problems,
  setup,
  loading,
  quiet,
  apps = [],
  onRun,
}: {
  problems: Problem[]
  setup: SetupNext | undefined
  loading: boolean
  quiet: { running: number; total: number; deploys: number }
  apps?: AppListEntry[]
  onRun: (spec: ActionSpec) => void
}) {
  const { t } = useTranslation('dashboard')
  const [all, setAll] = useState(false)
  // All clear: one slim row instead of a tall empty card, and the board lets neighbours use the width.
  if (!loading && problems.length === 0 && !setup) {
    return (
      <section
        aria-label={t('nextSteps.title')}
        data-quiet=""
        className={cn(
          'flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5',
          FLOATING_CARD,
        )}
      >
        <CircleCheckGlassIcon
          aria-hidden="true"
          className="size-5 shrink-0 text-tone-success"
        />
        <span className="text-sm font-medium text-foreground">
          {t('problems.allClear')}
        </span>
        <p className="min-w-0 flex-1 text-sm text-muted-foreground">
          {t('nextSteps.quiet', quiet)}
        </p>
        <Link to="/status" className={LINK}>
          {t('nextSteps.seeAll')}
        </Link>
      </section>
    )
  }
  const shown = all ? problems : problems.slice(0, MAX_SHOWN)
  const hidden = problems.length - MAX_SHOWN
  return (
    <section
      aria-label={t('nextSteps.title')}
      className={cn('space-y-2 p-3 sm:p-4', FLOATING_CARD)}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 px-1">
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('nextSteps.title')}
        </h2>
        <span className="flex items-baseline gap-3">
          {setup?.percent !== undefined ? (
            <Link to={setup.href} className={cn(LINK, 'tabular-nums')}>
              {t('nextSteps.setupProgress', { percent: setup.percent })}
            </Link>
          ) : null}
          <Link to="/status" className={LINK}>
            {t('nextSteps.seeAll')}
          </Link>
        </span>
      </div>
      {loading ? (
        <SkeletonList rows={2} />
      ) : (
        <ul className="space-y-1">
          {shown.map((p, i) => (
            <ProblemRow
              key={p.id}
              problem={p}
              focused={i === 0}
              app={
                p.resource === 'app'
                  ? apps.find((a) => a.name === p.name)
                  : undefined
              }
              onRun={onRun}
            />
          ))}
          {problems.length === 0 && setup ? (
            <SetupRow setup={setup} onRun={onRun} />
          ) : null}
        </ul>
      )}
      {!loading && hidden > 0 ? (
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={all}
          onClick={() => {
            setAll((v) => !v)
          }}
        >
          {all ? t('problems.less') : t('problems.more', { count: hidden })}
          <ChevronDownGlassIcon
            size="1.4em"
            aria-hidden="true"
            className={cn(
              'motion-safe:transition-transform',
              all && 'rotate-180',
            )}
          />
        </Button>
      ) : null}
    </section>
  )
}

export function NextSteps({
  summary,
  sample,
}: {
  summary: AppsSummary
  sample: AppListEntry[]
}) {
  const { t } = useTranslation('dashboard')
  const { visible, isLoading } = useDashboardAttention()
  const { data: guide } = useSetupGuide()
  const run = useSuggestionRunner()
  const now = useMinuteNow()
  const names = useMemo(() => pickSampleApps(sample, SAMPLE_APP_CAP), [sample])
  const deploys = useFleetDeploys(names)
  const problems = buildProblems(visible, attentionToSuggestions(visible, t))
  const next = buildNextSteps({ specs: [], guide, limit: 1 })[0]
  const setup =
    next?.source === 'setup'
      ? {
          stepId: next.stepId,
          inProgress: next.inProgress,
          href: next.href,
          percent: showGuideEntryPoints(guide)
            ? guide?.ready_percent
            : undefined,
        }
      : undefined
  const quiet = {
    running: summary.running,
    total: summary.total,
    deploys: deploysPerHour(flattenAttempts(deploys.byApp), now).total,
  }
  return (
    <NextStepsView
      problems={problems}
      setup={setup}
      loading={isLoading}
      quiet={quiet}
      apps={sample}
      onRun={run}
    />
  )
}
