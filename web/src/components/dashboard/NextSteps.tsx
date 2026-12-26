import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleDashedGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { buildNextSteps, type NextStep } from '../../lib/dashboardHome'
import {
  canActOnStep,
  showGuideEntryPoints,
  stepLink,
} from '../../lib/setupGuide'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useSetupGuide } from '../../queries/setupGuide'
import { FLOATING_CARD } from './cardStyle'

const MAX_SHOWN = 3

export type SetupStep = Extract<NextStep, { source: 'setup' }>

function SetupRow({ step, lead }: { step: SetupStep; lead: boolean }) {
  const { t } = useTranslation(['dashboard', 'getStarted'])
  const navigate = useNavigate()
  return (
    <li
      className={cn(
        'flex flex-wrap items-center gap-x-3 gap-y-2 px-3',
        lead ? 'rounded-xl bg-muted/50 py-3' : 'py-1',
      )}
    >
      <CircleDashedGlassIcon
        aria-hidden="true"
        className="size-8 shrink-0 text-muted-foreground"
      />
      <span className="min-w-0 flex-1 basis-40">
        <span className="block text-sm font-medium break-words text-foreground">
          {t(`getStarted:steps.${step.stepId}.title`)}
        </span>
        {lead ? (
          <span className="block text-sm text-muted-foreground">
            {t(`getStarted:steps.${step.stepId}.what`)}
          </span>
        ) : null}
      </span>
      <Button
        size="sm"
        variant={lead ? 'default' : 'outline'}
        className="ml-auto whitespace-nowrap"
        onClick={() => {
          void navigate(stepLink(step.href))
        }}
      >
        {step.inProgress
          ? t('dashboard:nextSteps.continue')
          : t(`getStarted:steps.${step.stepId}.cta`)}
      </Button>
    </li>
  )
}

/** The next open setup steps. Problems live in the page header, so none repeat here. */
export function NextStepsView({
  steps,
  percent,
}: {
  steps: SetupStep[]
  percent: number
}) {
  const { t } = useTranslation('dashboard')
  if (steps.length === 0) return null
  return (
    <section
      aria-label={t('nextSteps.title')}
      className={cn('space-y-2 p-3 sm:p-4', FLOATING_CARD)}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 px-1">
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('nextSteps.title')}
        </h2>
        <Link
          to="/get-started"
          className="text-xs text-muted-foreground tabular-nums hover:text-foreground max-sm:-my-1.5 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center"
        >
          {t('nextSteps.setupProgress', { percent })}
        </Link>
      </div>
      <ul className="space-y-1">
        {steps.map((s, i) => (
          <SetupRow key={s.id} step={s} lead={i === 0} />
        ))}
      </ul>
    </section>
  )
}

export function NextSteps() {
  const { data: guide } = useSetupGuide()
  const isRoot = useIsRoot()
  if (!guide || !showGuideEntryPoints(guide)) return null
  const steps = buildNextSteps({
    specs: [],
    guide: {
      ...guide,
      steps: guide.steps.filter((s) => canActOnStep(s.id, isRoot)),
    },
    limit: MAX_SHOWN,
  }).filter((s) => s.source === 'setup')
  return <NextStepsView steps={steps} percent={guide.ready_percent} />
}
