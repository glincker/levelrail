import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter } from '@/components/ui/modal-shell'
import { cn } from '@/lib/utils'
import { OPTIONAL_STEPS, type OnboardingStepId } from './onboardingSteps'

export interface OnboardingShellProps {
  steps: readonly OnboardingStepId[]
  index: number
  children: ReactNode
  busy?: boolean
  /** Steps the server reports as set up. */
  done?: ReadonlySet<OnboardingStepId>
  /** Jumps to a step from the rail. */
  onSelect: (index: number) => void
  /** Label of the primary button; defaults to Continue. */
  continueLabel?: string
  /** The step body has its own primary action, so Continue steps back. */
  quietContinue?: boolean
  onBack: () => void
  onSkip: () => void
  onContinue: () => void
  /** Opts out for good; offered on the first step. */
  onDismiss?: () => void
}

/** OnboardingShell frames one step: a rail (compact stepper under lg), the step body and the modal footer. */
export function OnboardingShell({
  steps,
  index,
  children,
  busy = false,
  done: doneSteps,
  onSelect,
  continueLabel,
  quietContinue = false,
  onBack,
  onSkip,
  onContinue,
  onDismiss,
}: OnboardingShellProps) {
  const { t } = useTranslation('onboarding')
  const headingRef = useRef<HTMLHeadingElement>(null)
  const first = useRef(true)
  const id = steps[index] ?? 'profile'

  // Move focus to the heading on a step change so screen readers announce it; never on first paint.
  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    headingRef.current?.focus()
  }, [index])

  return (
    <div className="grid gap-6 lg:grid-cols-[13rem_minmax(0,1fr)]">
      <nav aria-label={t('rail.label')} className="hidden lg:block">
        <ol className="space-y-1">
          {steps.map((step, i) => {
            const done = doneSteps?.has(step) ?? false
            const current = i === index
            return (
              <li key={step}>
                <button
                  type="button"
                  aria-current={current ? 'step' : undefined}
                  disabled={busy}
                  onClick={() => onSelect(i)}
                  aria-label={[
                    t('rail.progress', {
                      current: i + 1,
                      total: steps.length,
                      name: t(`steps.${step}.label`),
                    }),
                    ...(done ? [t('rail.done')] : []),
                  ].join(', ')}
                  className={cn(
                    'flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50',
                    current
                      ? 'bg-muted font-medium text-foreground'
                      : 'text-muted-foreground hover:bg-muted/50',
                  )}
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      'flex size-6 shrink-0 items-center justify-center rounded-full border text-xs tabular-nums',
                      done
                        ? 'border-transparent bg-state-accent text-background'
                        : 'border-border',
                    )}
                  >
                    {done ? <CheckGlassIcon className="size-3.5" /> : i + 1}
                  </span>
                  {t(`steps.${step}.label`)}
                </button>
              </li>
            )
          })}
        </ol>
      </nav>

      <div className="min-w-0 space-y-5">
        <p className="text-sm text-muted-foreground tabular-nums lg:hidden">
          {t('rail.progress', {
            current: index + 1,
            total: steps.length,
            name: t(`steps.${id}.label`),
          })}
        </p>
        <div className="max-w-2xl space-y-1">
          <h2
            ref={headingRef}
            tabIndex={-1}
            className="text-lg font-semibold text-foreground outline-none"
          >
            {t(`steps.${id}.title`)}
            {OPTIONAL_STEPS.includes(id) ? (
              <span className="ml-2 text-sm font-normal text-muted-foreground">
                {t('optional')}
              </span>
            ) : null}
          </h2>
          {doneSteps?.has(id) ? (
            <Badge variant="success">
              <CircleCheckGlassIcon aria-hidden="true" />
              {t('setUp')}
            </Badge>
          ) : null}
          <p className="text-sm text-muted-foreground">
            {t(`steps.${id}.description`)}
          </p>
        </div>
        <div className="max-w-2xl">{children}</div>
        <ModalFooter
          status={
            onDismiss && index === 0 ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={onDismiss}
              >
                {t('footer.dismiss')}
              </Button>
            ) : undefined
          }
        >
          {index > 0 ? (
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={onBack}
            >
              {t('footer.back')}
            </Button>
          ) : null}
          <Button
            type="button"
            variant="ghost"
            disabled={busy}
            onClick={onSkip}
          >
            {t('footer.skip')}
          </Button>
          <Button
            type="button"
            variant={quietContinue ? 'outline' : 'default'}
            disabled={busy}
            onClick={onContinue}
          >
            {continueLabel ?? t('footer.continue')}
          </Button>
        </ModalFooter>
      </div>
    </div>
  )
}
