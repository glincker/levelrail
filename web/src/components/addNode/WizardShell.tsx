import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import {
  BrandIcon,
  isBrandIconName,
  type BrandIconName,
} from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import '@/styles/orbitMotion.css'

// Moves focus to the dialog title when dep changes (not on mount) so each step is announced.
// eslint-disable-next-line react-refresh/only-export-components
export function useFocusStepTitle(dep: string) {
  const prev = useRef(dep)
  useEffect(() => {
    if (prev.current === dep) return
    prev.current = dep
    document
      .querySelector<HTMLElement>('[data-slot="wizard-step-title"]')
      ?.focus()
  }, [dep])
}

// Step heading under the modal title; focusable so a step change is announced.
export function StepHeader({
  title,
  description,
}: {
  title: ReactNode
  description?: ReactNode
}) {
  return (
    <div className="space-y-1">
      <h3
        data-slot="wizard-step-title"
        tabIndex={-1}
        className="flex items-center gap-2 text-base font-medium text-foreground outline-none"
      >
        {title}
      </h3>
      {description ? (
        <p className="text-sm text-muted-foreground">{description}</p>
      ) : null}
    </div>
  )
}

export type WizardPhase = 'choose' | 'prepare' | 'review' | 'connect'

const PHASES: readonly WizardPhase[] = [
  'choose',
  'prepare',
  'review',
  'connect',
]

// Core disc with one ring and the chosen brand riding it; static under reduced motion.
function MiniScene({ brand }: { brand: string | null }) {
  const known: BrandIconName | null =
    brand && isBrandIconName(brand) ? brand : null
  return (
    <div
      aria-hidden="true"
      className="relative isolate grid size-16 shrink-0 place-items-center @xl:size-24"
    >
      <div className="orbit-core-breathe absolute size-10 rounded-full bg-(--glinr-accent-soft) opacity-70 blur-lg @xl:size-14" />
      <div className="orbit-ring-a absolute inset-1 rounded-full border border-border/50">
        <div className="absolute inset-0 rotate-[35deg]">
          <span className="absolute top-0 left-1/2 -translate-x-1/2 -translate-y-1/2">
            <span className="orbit-counter-a block">
              <span className="block -rotate-[35deg]">
                <span className="grid size-6 place-items-center rounded-full bg-card shadow-(--glinr-elev-2) ring-1 ring-foreground/10 @xl:size-8">
                  {known ? (
                    <BrandIcon name={known} className="size-3.5 @xl:size-4" />
                  ) : (
                    <span className="size-1.5 rounded-full bg-(--glinr-accent-ring)" />
                  )}
                </span>
              </span>
            </span>
          </span>
        </div>
      </div>
      <div className="relative z-10 grid size-8 place-items-center rounded-full bg-card shadow-(--glinr-elev-3) ring-1 ring-foreground/10 @xl:size-10">
        <ServerGlassIcon className="size-4 @xl:size-5" />
      </div>
    </div>
  )
}

// Rail stepper at wide containers, dots on narrow ones; the same list serves both.
export function WizardShell({
  phase,
  brand,
  title,
  phases,
  skipped = [],
  children,
}: {
  phase: WizardPhase
  brand: string | null
  /** Aside title; defaults to the Add server title. */
  /** null when the surrounding modal already names the flow. */
  title?: string | null
  /** Phase label overrides; unset phases keep the Add server labels. */
  phases?: Partial<Record<WizardPhase, string>>
  /** Phases this flow never visits: they stay in the list, muted, so the step count never changes. */
  skipped?: readonly WizardPhase[]
  children: ReactNode
}) {
  const { t } = useTranslation('nodes')
  const shown = PHASES
  const current = shown.indexOf(phase)
  // The counter covers only the phases this flow visits; the list above keeps all four.
  const visited = shown.filter((p) => !skipped.includes(p))
  const visitedAt = visited.indexOf(phase)
  return (
    <div className="min-w-0 @container">
      <div className="grid gap-4 grid-cols-[minmax(0,1fr)] @xl:grid-cols-[10rem_minmax(0,1fr)] @xl:gap-6">
        <aside className="flex items-center gap-3 pr-10 @xl:pr-0 @xl:flex-col @xl:items-start @xl:gap-4">
          {/* In a titled modal the scene is decoration a phone has no room for. */}
          <div className={cn(title === null && 'hidden @xl:block')}>
            <MiniScene brand={brand} />
          </div>
          <div className="min-w-0">
            {title === null ? null : (
              <p className="text-sm font-medium text-foreground">
                {title ?? t('wizard.title')}
              </p>
            )}
            <p className="text-xs text-muted-foreground @xl:hidden">
              {t('wizard.stepOf', {
                current: (visitedAt < 0 ? current : visitedAt) + 1,
                total: visited.length,
              })}
            </p>
          </div>
          <ol
            aria-label={t('wizard.stepsLabel')}
            className="ml-auto flex items-center gap-2 @xl:ml-0 @xl:flex-col @xl:items-stretch @xl:gap-3"
          >
            {shown.map((p, i) => {
              const skip = skipped.includes(p)
              const done = i < current && !skip
              const active = i === current
              return (
                <li
                  key={p}
                  aria-current={active ? 'step' : undefined}
                  className={cn(
                    "relative flex items-center gap-2 text-sm @xl:not-last:after:absolute @xl:not-last:after:top-5 @xl:not-last:after:left-2.5 @xl:not-last:after:-bottom-3 @xl:not-last:after:w-px @xl:not-last:after:bg-foreground/10 @xl:not-last:after:content-['']",
                    // Dots show only visited phases so they match the counter; the wide rail keeps all four.
                    skip && 'hidden @xl:flex',
                  )}
                >
                  <span
                    className={cn(
                      'grid size-2.5 shrink-0 place-items-center rounded-full bg-muted ring-1 ring-inset ring-transparent @xl:size-5',
                      active && 'bg-state-selected ring-state-accent/60',
                      done && 'bg-tone-accent-solid text-background',
                      skip && 'opacity-50',
                    )}
                  >
                    {done ? (
                      <CheckGlassIcon className="hidden size-3.5 @xl:block" />
                    ) : (
                      <span className="hidden text-xs @xl:block">{i + 1}</span>
                    )}
                  </span>
                  <span
                    className={cn(
                      'sr-only @xl:not-sr-only',
                      active
                        ? 'font-medium text-foreground'
                        : 'text-muted-foreground',
                    )}
                  >
                    {phases?.[p] ?? t(`wizard.steps.${p}`)}
                    {skip ? (
                      <span className="sr-only">
                        {' '}
                        ({t('wizard.stepSkipped')})
                      </span>
                    ) : null}
                  </span>
                </li>
              )
            })}
          </ol>
        </aside>
        <div className="min-w-0 space-y-4">{children}</div>
      </div>
    </div>
  )
}

// ref: f87300fbaf9e
