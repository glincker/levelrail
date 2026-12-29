import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { OnboardingStepId } from './onboardingSteps'
import { StepRail } from './StepRail'

export interface OnboardingShellProps {
  steps: readonly OnboardingStepId[]
  step: OnboardingStepId
  /** Where the step stands on the rail: itself, or the hub that opened it. */
  stop: OnboardingStepId
  children: ReactNode
  /** Steps the server or this run reports as set up. */
  done?: ReadonlySet<OnboardingStepId>
  /** What is still running in the background. */
  tray?: ReactNode
  onSelect: (step: OnboardingStepId) => void
  continueLabel: string
  /** The step body has its own primary action, so Continue steps back. */
  quietContinue?: boolean
  /** The picture fills the card and the body waits behind it. */
  full?: boolean
  /** Opens the body from a full picture; left out when there is none. */
  onOpenBody?: () => void
  /** Words of a full picture that follow what happens, instead of the fixed ones. */
  headline?: { title: string; line: string }
  /** Shown beside a full picture, under the actions where there is no room. */
  aside?: ReactNode
  onBack?: () => void
  onContinue: () => void
  /** Jumps to the end; offered on the optional steps. */
  onFinish?: () => void
  /** Opts out for good; offered on the first step. */
  onDismiss?: () => void
}

/** OnboardingShell lays out one step beside its picture: the progress rail, the body and the actions. */
export function OnboardingShell({
  steps,
  step,
  stop,
  children,
  done,
  tray,
  onSelect,
  continueLabel,
  quietContinue = false,
  full = false,
  onOpenBody,
  headline,
  aside,
  onBack,
  onContinue,
  onFinish,
  onDismiss,
}: OnboardingShellProps) {
  const { t } = useTranslation('onboarding')
  const headingRef = useRef<HTMLHeadingElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const first = useRef(true)
  const confirmed = full && !headline && step !== 'finish'
  const continueButton = (
    <Button
      type="button"
      size={full ? 'lg' : undefined}
      variant={quietContinue ? 'outline' : 'default'}
      onClick={onContinue}
    >
      {continueLabel}
    </Button>
  )

  // Move focus to the heading when the step or its layout changes so screen readers announce it; never on first paint.
  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    bodyRef.current?.scrollTo?.({ top: 0 })
    headingRef.current?.focus()
  }, [step, full])

  return (
    <>
      <StepRail
        steps={steps}
        step={stop}
        done={done}
        label={t('rail.label')}
        onSelect={onSelect}
      />
      <div
        ref={bodyRef}
        className="onboarding-step min-h-0 flex-1 overflow-y-auto px-4 py-4 sm:px-7 sm:py-5"
      >
        <div
          className={cn(
            full
              ? 'flex min-h-full flex-col items-center justify-end gap-5 text-center'
              : 'space-y-5',
            // Keeps the centred words clear of the card floated on the right.
            full && aside && 'xl:pr-80',
          )}
        >
          <div className={full ? 'space-y-2' : 'space-y-1'}>
            {confirmed ? (
              <p className="flex items-center justify-center gap-2 text-base font-medium">
                <CircleCheckGlassIcon
                  aria-hidden="true"
                  className="size-7 shrink-0 text-tone-success"
                />
                {t('finish.set')}
              </p>
            ) : null}
            <h2
              ref={headingRef}
              tabIndex={-1}
              className={cn(
                'max-w-full font-semibold tracking-tight text-balance wrap-anywhere outline-none',
                full ? 'text-4xl sm:text-5xl' : 'text-2xl',
              )}
            >
              {headline?.title ??
                t(`steps.${step}.${confirmed ? 'label' : 'title'}`)}
            </h2>
            <p
              className={cn(
                'text-pretty',
                full ? 'text-lg' : 'text-base text-muted-foreground',
              )}
            >
              {headline?.line ??
                (full
                  ? t(confirmed ? 'moment.line' : 'moment.ready')
                  : t(`steps.${step}.description`))}
            </p>
          </div>
          {full && aside ? (
            <div className="onboarding-aside order-last w-full max-w-md rounded-2xl p-4 text-left xl:absolute xl:top-1/5 xl:right-7 xl:w-76">
              {aside}
            </div>
          ) : null}
          {full ? (
            <div className="flex flex-wrap items-center justify-center gap-2">
              {onOpenBody ? (
                <Button
                  type="button"
                  size="lg"
                  variant="outline"
                  onClick={onOpenBody}
                >
                  {t(confirmed ? 'moment.change' : 'moment.summary')}
                </Button>
              ) : null}
              {continueButton}
            </div>
          ) : (
            children
          )}
        </div>
      </div>
      <footer className="flex shrink-0 flex-wrap items-center gap-2 px-4 py-3 sm:px-7 sm:py-4">
        {onBack ? (
          <Button type="button" variant="outline" onClick={onBack}>
            {t('footer.back')}
          </Button>
        ) : null}
        {onDismiss ? (
          <Button
            type="button"
            variant="ghost"
            className="text-muted-foreground"
            onClick={onDismiss}
          >
            {t('footer.dismiss')}
          </Button>
        ) : null}
        {tray}
        <span className="ml-auto flex flex-wrap items-center justify-end gap-2">
          {onFinish ? (
            <Button
              type="button"
              variant="ghost"
              className="text-muted-foreground"
              onClick={onFinish}
            >
              {t('footer.finishSetup')}
            </Button>
          ) : null}
          {full ? null : continueButton}
        </span>
      </footer>
    </>
  )
}
