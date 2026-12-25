import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useIsFetching } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { useOnboardingFlow } from './onboardingContext'
import { groupSteps, type OnboardingStepId } from './onboardingSteps'
import { rise } from './rise'
import { STEP_ICONS } from './stepIcons'
import { useExtraSteps } from './useExtraSteps'
import { useSetupTasks, type TaskState } from './useSetupTasks'
import { useStepDone } from './useStepDone'

type TileState = 'done' | 'running' | 'failed' | 'open' | 'checking'

function RunningMark({ className }: { className?: string }) {
  return <LevelrailLoader decorative className={className} />
}

const MARKS = {
  done: { Icon: CircleCheckGlassIcon, tone: 'text-tone-success' },
  running: {
    Icon: RunningMark,
    tone: 'text-brand',
  },
  failed: { Icon: CircleAlertGlassIcon, tone: 'text-tone-danger' },
} as const

function Tile({ id, state }: { id: OnboardingStepId; state: TileState }) {
  const { t } = useTranslation('onboarding')
  const { goTo } = useOnboardingFlow()
  const Icon = STEP_ICONS[id]
  const mark = state === 'open' || state === 'checking' ? null : MARKS[state]
  return (
    <button
      type="button"
      onClick={() => goTo(id)}
      className="flex h-full w-full items-center gap-2.5 rounded-xl bg-card/70 px-2.5 py-1 @lg:py-1.5 text-left shadow-xs outline-none hover:bg-card focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <Icon aria-hidden="true" className="size-6 shrink-0 text-brand" />
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium wrap-anywhere">
          {t(`steps.${id}.label`)}
        </span>
        {state === 'checking' ? (
          <span role="status" className="flex h-5 items-center">
            <span className="sr-only">{t('extras.state.checking')}</span>
            <Skeleton className="h-3 w-14" />
          </span>
        ) : (
          <span className="flex items-center gap-1 text-sm text-muted-foreground">
            {mark ? (
              <mark.Icon
                aria-hidden="true"
                className={cn('size-4 shrink-0', mark.tone)}
              />
            ) : null}
            {t(`extras.state.${state}`)}
          </span>
        )}
      </span>
    </button>
  )
}

/** ExtrasStep is the hub of everything that can wait: each tile opens its own guided screen and comes back here. */
export default function ExtrasStep() {
  const { t } = useTranslation('onboarding')
  const extras = useExtraSteps()
  // Only admins reach this step.
  const done = useStepDone(true, true)
  // Until the first answers are in, "not set up" would be a guess.
  const checking =
    useIsFetching({ predicate: (q) => q.state.status === 'pending' }) > 0
  const tasks = useSetupTasks()
  const stateOf = (id: OnboardingStepId): TileState => {
    const has = (state: TaskState) =>
      tasks.some((task) => task.step === id && task.state === state)
    if (has('running')) return 'running'
    if (has('failed')) return 'failed'
    if (done.has(id)) return 'done'
    return checking ? 'checking' : 'open'
  }
  return (
    <div className="@container">
      <div className="grid gap-2 @lg:grid-cols-3 @lg:gap-3">
        {groupSteps(extras).map(({ group, steps }, i) => (
          <section
            key={group}
            aria-label={t(`rail.groups.${group}`)}
            className={cn('rounded-2xl bg-foreground/4 p-2', rise(i))}
          >
            <h3 className="px-1.5 pb-1 text-sm font-medium text-muted-foreground">
              {t(`rail.groups.${group}`)}
            </h3>
            <ul className="grid grid-cols-2 gap-1.5 @lg:grid-cols-1">
              {steps.map((id) => (
                <li key={id}>
                  <Tile id={id} state={stateOf(id)} />
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  )
}

// ref: 809902ce0953
