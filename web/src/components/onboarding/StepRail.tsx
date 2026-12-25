import { useTranslation } from 'react-i18next'
import { CheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { groupSteps, type OnboardingStepId } from './onboardingSteps'

/** StepRail shows progress by group: one named bar per group, cut into its steps. Solid is set up, dashed was passed by, faint is still ahead. */
export function StepRail({
  steps,
  step,
  done,
  label,
  onSelect,
}: {
  steps: readonly OnboardingStepId[]
  step: OnboardingStepId
  done?: ReadonlySet<OnboardingStepId>
  label: string
  onSelect: (step: OnboardingStepId) => void
}) {
  const { t } = useTranslation('onboarding')
  const index = steps.indexOf(step)
  // Leaving a step behind is not the same as having set it up.
  const lookOf = (s: OnboardingStepId) =>
    done?.has(s) ? 'done' : steps.indexOf(s) < index ? 'open' : 'ahead'
  const progress = (s: OnboardingStepId) =>
    t('rail.progress', {
      current: steps.indexOf(s) + 1,
      total: steps.length,
      name: t(`steps.${s}.label`),
    })
  return (
    <nav aria-label={label} className="shrink-0 px-4 pt-3 sm:px-7 sm:pt-4">
      <div className="flex gap-2 sm:gap-3">
        {groupSteps(steps).map((g) => {
          const open = g.steps.includes(step)
          return (
            <div key={g.group} className="min-w-0 flex-auto">
              <ol className="flex gap-1">
                {g.steps.map((s) => {
                  const look = lookOf(s)
                  const state = look === 'ahead' ? [] : [t(`rail.${look}`)]
                  return (
                    <li key={s} className="min-w-0 flex-1">
                      <button
                        type="button"
                        aria-current={s === step ? 'step' : undefined}
                        aria-label={[progress(s), ...state].join(', ')}
                        title={[t(`steps.${s}.label`), ...state].join(', ')}
                        onClick={() => onSelect(s)}
                        className="group flex h-6 w-full items-center rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
                      >
                        <span
                          className={cn(
                            'w-full',
                            look === 'open'
                              ? 'border-t-2 border-dashed border-foreground/40 group-hover:border-foreground/70'
                              : 'rounded-full',
                            look !== 'open' && (s === step ? 'h-1.5' : 'h-1'),
                            look === 'done' && 'bg-state-accent',
                            look === 'ahead' &&
                              (s === step
                                ? 'bg-foreground/70'
                                : 'bg-foreground/12 group-hover:bg-foreground/25'),
                          )}
                        />
                      </button>
                    </li>
                  )
                })}
              </ol>
              <p
                aria-hidden="true"
                className={cn(
                  'hidden items-center gap-1 text-sm sm:flex',
                  open ? 'font-medium' : 'text-muted-foreground',
                )}
              >
                {t(`rail.groups.${g.group}`)}
                {g.steps.every((s) => done?.has(s)) ? (
                  <CheckGlassIcon className="size-4 shrink-0 text-tone-success" />
                ) : null}
              </p>
            </div>
          )
        })}
      </div>
      <p className="text-sm text-muted-foreground tabular-nums sm:hidden">
        {progress(step)}
      </p>
    </nav>
  )
}

// ref: 93d23dc1c075
