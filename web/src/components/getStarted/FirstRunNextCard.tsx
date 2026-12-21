import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import {
  firstRunNextSteps,
  type FirstRunNextKey,
  type FirstRunNextState,
} from '../../lib/firstRunNextSteps'

const QUIET =
  'inline-flex items-center gap-1 max-sm:min-h-8 text-xs font-medium text-foreground underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-ring'

function StepLink({
  step,
  name,
  className,
  primary,
  children,
}: {
  step: FirstRunNextKey
  name: string
  className: string
  primary: boolean
  children: ReactNode
}) {
  if (step === 'domain') {
    return (
      <Link
        data-primary={primary || undefined}
        to="/apps/$name/domains"
        params={{ name }}
        className={className}
      >
        {children}
      </Link>
    )
  }
  if (step === 'alert') {
    return (
      <Link
        data-primary={primary || undefined}
        to="/apps/$name/alerts"
        params={{ name }}
        className={className}
      >
        {children}
      </Link>
    )
  }
  return (
    <Link
      data-primary={primary || undefined}
      to="/backups"
      className={className}
    >
      {children}
    </Link>
  )
}

/** FirstRunNextCard lists the unfinished next steps for a running app, one primary action and quiet links for the rest. */
export function FirstRunNextCard({
  name,
  state,
}: {
  name: string
  state: FirstRunNextState
}) {
  const { t } = useTranslation('getStarted')
  const pending = firstRunNextSteps(state).filter((s) => !s.done)
  const primary = pending.find((s) => s.primary)
  if (!primary) return null
  return (
    <section
      aria-labelledby="first-run-next-title"
      className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-border bg-card p-3 shadow-sm"
    >
      <h2
        id="first-run-next-title"
        className="text-sm font-semibold text-foreground"
      >
        {t('nextRun.title')}
      </h2>
      <StepLink
        step={primary.key}
        name={name}
        primary
        className={`${buttonVariants({ size: 'sm' })} max-sm:min-h-8`}
      >
        {t(`nextRun.${primary.key}`)}
      </StepLink>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        {pending
          .filter((s) => !s.primary)
          .map((s) => (
            <StepLink
              key={s.key}
              step={s.key}
              name={name}
              primary={false}
              className={QUIET}
            >
              {t(`nextRun.${s.key}`)}
              <ArrowRightGlassIcon aria-hidden className="size-4" />
            </StepLink>
          ))}
      </div>
    </section>
  )
}

// ref: fa660c4ef18e
