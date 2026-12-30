import {
  Suspense,
  lazy,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react'
import type { ComponentType, MouseEvent, ReactNode } from 'react'
import { CatchBoundary } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  clearRun,
  readRun,
  writeRun,
  type OnboardingRun,
} from '../../lib/onboardingRun'
import { preloadArt } from '../../lib/onboardingArt'
import { leaveOnboarding } from '../../lib/onboardingTakeover'
import { connectionCount, gitProviderKeys } from '../../queries/gitProviders'
import type { GitProviderStatus } from '../../types/gitProviders'
import {
  OnboardingTransitionError,
  onboardingActive,
  useMeOnboarding,
  useSetOnboarding,
  type MeOnboarding,
  type OnboardingUpdate,
} from '../../queries/meOnboarding'
import { AppLive } from './AppLive'
import { FinishStep } from './FinishStep'
import { FloatingStage } from './FloatingStage'
import { IntentStep } from './IntentStep'
import { LiveBurst } from './LiveBurst'
import {
  OnboardingFlowContext,
  type OnboardingDraft,
} from './onboardingContext'
import {
  INTENT_PATHS,
  MEMBER_STEPS,
  SKIPPABLE_STEPS,
  isMoment,
  placeOnPath,
  resumeStep,
  stepLayout,
  withoutLive,
} from './onboardingSteps'
import { OnboardingShell } from './OnboardingShell'
import type { OnboardingStepId, StageLayout } from './onboardingSteps'
import { StageStory } from './StageStory'
import { changeStep } from './stepTransition'
import { ProfileStep } from './ProfileStep'
import { ServerAttentionPanel } from './ServerAttentionPanel'
import { SetupTray } from './SetupTray'
import { TourStep } from './TourStep'
import { useExtraSteps } from './useExtraSteps'
import { useRecommendedIntent } from './useRecommendedIntent'
import { useRunApp } from './useRunApp'
import { useServerAttention } from './useServerAttention'
import { useStepDone } from './useStepDone'

const LOAD = {
  preferences: () =>
    import('./PreferencesStep').then((m) => ({ default: m.PreferencesStep })),
  usage: () => import('./UsageStep'),
  server: () => import('./ServerCheckStep'),
  timezone: () => import('./TimezoneStep'),
  address: () => import('./AddressStep'),
  app: () => import('./AppStep'),
  bring: () => import('./BringStep'),
  signin: () => import('./SigninStep'),
  email: () => import('./EmailStep'),
  backups: () => import('./BackupsStep'),
  git: () => import('./GitStep'),
  extensions: () => import('./ExtensionsStep'),
  twofactor: () => import('./TwoFactorStep'),
  notifications: () => import('./NotificationsStep'),
  updates: () => import('./UpdatesStep'),
  invite: () => import('./InviteStep'),
  cli: () => import('./CliStep'),
  agent: () => import('./AgentStep'),
  extras: () => import('./ExtrasStep'),
}
type LoadedStep = keyof typeof LOAD
const isLoaded = (step: OnboardingStepId): step is LoadedStep => step in LOAD
const LAZY: Partial<Record<string, ComponentType>> = Object.fromEntries(
  Object.entries(LOAD).map(([step, load]) => [step, lazy(load)]),
)
const READY = new Map<OnboardingStepId, ComponentType>()

/** Fetches a step ahead, so it opens complete: a lazy component shows its placeholder once even when its file is there. */
function preloadStep(step: OnboardingStepId): void {
  preloadArt(step)
  if (!isLoaded(step) || READY.has(step)) return
  LOAD[step]().then(
    (m) => READY.set(step, m.default),
    () => undefined,
  )
}

const BUILT_IN: Partial<Record<OnboardingStepId, ComponentType>> = {
  intent: IntentStep,
  profile: ProfileStep,
  tour: TourStep,
  finish: FinishStep,
}
const bodyOf = (step: OnboardingStepId): ComponentType | undefined =>
  BUILT_IN[step] ?? READY.get(step) ?? LAZY[step]

// Links out of these steps connect or import something, so they come back to the same step.
const ROUND_TRIP_STEPS: readonly OnboardingStepId[] = [
  'app',
  'live',
  'bring',
  'git',
]

/** Mounted once per step: the component is picked then and never swapped, which would drop what is typed. */
function StepBody({ step }: { step: OnboardingStepId }) {
  const [body] = useState(() => ({ Body: bodyOf(step) }))
  return body.Body ? <body.Body /> : null
}

function StepFailed() {
  const { t } = useTranslation('onboarding')
  return (
    <p role="alert" className="text-sm text-destructive">
      {t('errors.step')}
    </p>
  )
}

function Stage({
  art,
  layout,
  onSkip,
  story,
  children,
}: {
  art: OnboardingStepId
  layout?: StageLayout
  onSkip?: () => void
  story?: ReactNode
  children: ReactNode
}) {
  const { t } = useTranslation('onboarding')
  return (
    <FloatingStage
      art={art}
      layout={layout}
      story={story}
      title={t('page.title')}
      actions={
        onSkip ? (
          <Button type="button" variant="ghost" onClick={onSkip}>
            {t('footer.skip')}
          </Button>
        ) : null
      }
    >
      {children}
    </FloatingStage>
  )
}

function Notice({
  onSkip,
  children,
}: {
  onSkip?: () => void
  children: ReactNode
}) {
  return (
    <Stage art="intent" onSkip={onSkip}>
      <div className="flex flex-1 flex-col justify-center gap-4 p-6 sm:p-10">
        {children}
      </div>
    </Stage>
  )
}

function ActiveFlow({
  onboarding,
  onLeave,
  root,
}: {
  onboarding: MeOnboarding
  onLeave: () => void
  root: boolean
}) {
  const { t } = useTranslation('onboarding')
  const qc = useQueryClient()
  const { mutateAsync } = useSetOnboarding()
  const recommended = useRecommendedIntent(root)
  const [run, setRun] = useState<OnboardingRun>(() => {
    const { intent, app } = readRun()
    return { intent, app }
  })
  const [draft, setDraft] = useState<OnboardingDraft>({})
  // Stable, so a step can save its draft from an effect.
  const patchDraft = useCallback(
    (patch: OnboardingDraft) => setDraft((d) => ({ ...d, ...patch })),
    [],
  )
  // Being here ends any trip to a connect page.
  useEffect(() => writeRun(run), [run])
  const intent = run.intent ?? recommended

  // Only picks what is shown: each step's own endpoints enforce root or write access.
  const available = useExtraSteps()
  const extras = root ? available : []
  const order = root ? INTENT_PATHS[intent] : MEMBER_STEPS
  const path = withoutLive(order, run.app !== undefined)
  const runApp = useRunApp(run.app?.name)
  // moment is settled when a step opens: a form that was just saved must not vanish under the person.
  const [entry, setEntry] = useState(() => {
    // An older account has its server running: it starts where what is new and what is missing are listed.
    const at =
      root && onboarding.card === 'whats_new' && !onboarding.started_at
        ? 'extras'
        : resumeStep([...path, ...extras], onboarding.current_step)
    return { step: at, moment: isMoment(at) }
  })
  // A step can leave the path once its feature turns out to be off.
  const step = extras.includes(entry.step)
    ? entry.step
    : (placeOnPath(path, entry.step) ?? 'finish')
  const moment = entry.step === step ? entry.moment : isMoment(step)
  const layout = stepLayout(step, moment)
  const isExtra = extras.includes(step)
  // The hub stands in for the screens it opens.
  const stop = placeOnPath(path, step) ?? step
  const index = path.indexOf(stop)
  const isLast = index === path.length - 1
  const next = isExtra ? stop : path[index + 1]
  useEffect(() => {
    if (next) preloadStep(next)
  }, [next])

  const attention = useServerAttention(root && step === 'finish')

  const save = async (...updates: OnboardingUpdate[]) => {
    try {
      for (const update of updates) await mutateAsync(update)
    } catch (e) {
      toast.add({
        title:
          e instanceof OnboardingTransitionError
            ? t('errors.transition')
            : t('errors.save'),
        type: 'error',
      })
    }
  }
  const rank = (s: OnboardingStepId) =>
    order.indexOf(placeOnPath(order, s) ?? s) + (extras.includes(s) ? 0.5 : 0)
  const goTo = (to: OnboardingStepId) => {
    const opens = isMoment(to, done)
    // Any way out of email setup ends the detour.
    if (step === 'email') patchDraft({ returnTo: undefined })
    changeStep(
      // The live screen joins the path with the deploy that opens it.
      rank(to) < rank(step) ? 'back' : 'forward',
      () => setEntry({ step: to, moment: opens }),
      { from: layout, to: stepLayout(to, opens) },
    )
    void save({ state: 'in_progress', current_step: to })
  }
  const openBody = () =>
    changeStep('forward', () => setEntry({ step, moment: false }), {
      from: layout,
      to: stepLayout(step, false),
    })
  // The screen closes at once: a failed save must never keep someone in setup.
  const end = (...updates: OnboardingUpdate[]) => {
    leaveOnboarding()
    void save(...updates)
  }
  const later = () => end({ state: 'snoozed', current_step: step })
  const complete = () => {
    clearRun()
    // The server only completes a flow that is in progress.
    if (onboarding.state === 'in_progress') end({ state: 'completed' })
    else end({ state: 'in_progress' }, { state: 'completed' })
  }

  const done = new Set(
    useStepDone(root, stop === 'extras' || step === 'finish'),
  )
  if (run.app) done.add('app')
  // An app that runs has answered the first question too.
  if (run.intent || done.has('app')) done.add('intent')
  if (extras.length > 0 && extras.every((s) => done.has(s))) done.add('extras')
  if (runApp.live) done.add('live')
  // Nothing to set up there: having seen it is all.
  if (path.includes('tour') && index > path.indexOf('tour')) done.add('tour')
  const doneKey = [...done].join()

  const returnTo = step === 'email' ? draft.returnTo : undefined
  const onContinue = () => {
    if (returnTo) return goTo(returnTo)
    if (isLast) {
      complete()
      return onLeave()
    }
    if (step === 'intent' && !run.intent) setRun((r) => ({ ...r, intent }))
    goTo(next ?? 'finish')
  }
  const previous = isExtra ? stop : path[index - 1]
  const onBack = previous ? () => goTo(previous) : undefined

  const onClickCapture = (e: MouseEvent<HTMLDivElement>) => {
    const a = (e.target as Element).closest('a[href^="/"]')
    if (!a || a.getAttribute('target') === '_blank') return
    if (ROUND_TRIP_STEPS.includes(step)) {
      const known = qc.getQueryData<GitProviderStatus[]>(gitProviderKeys.all)
      writeRun({ ...run, away: { providers: connectionCount(known) } })
    } else if (isLast) complete()
    else later()
  }

  const skippable = SKIPPABLE_STEPS.includes(step) && !done.has(step)
  const flow = useMemo(
    () => ({
      run,
      intent,
      recommended,
      draft,
      setDraft: patchDraft,
      update: (patch: Partial<OnboardingRun>) =>
        setRun((r) => ({ ...r, ...patch })),
      goTo,
    }),
    // goTo reads the step, its layout and what is done, to pick the transition.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [run, intent, recommended, step, moment, doneKey, draft],
  )
  return (
    <OnboardingFlowContext.Provider value={flow}>
      <div onClickCapture={onClickCapture}>
        {step === 'live' ? <LiveBurst /> : null}
        <Stage
          // The picture with the open app waits until it really answers.
          art={step === 'live' ? (runApp.live ? 'finish' : 'app') : step}
          layout={layout}
          story={
            root ? (
              <StageStory
                step={step}
                passedServer={
                  path.includes('server') &&
                  index > path.indexOf('server') &&
                  !attention.needed
                }
              />
            ) : null
          }
          onSkip={() => {
            later()
            onLeave()
          }}
        >
          <OnboardingShell
            steps={path}
            step={step}
            stop={stop}
            done={done}
            onSelect={goTo}
            quietContinue={skippable && !returnTo}
            full={moment}
            onOpenBody={moment && step !== 'live' ? openBody : undefined}
            headline={
              step === 'live' && run.app
                ? {
                    title: t(runApp.live ? 'story.live' : 'live.starting', {
                      name: run.app.name,
                    }),
                    line: t(runApp.live ? 'live.ready' : 'live.wait'),
                  }
                : step === 'finish' && attention.needed
                  ? {
                      title: t('finish.attention'),
                      line: t('finish.attentionLine'),
                    }
                  : step === 'finish' && attention.checking
                    ? {
                        title: t('steps.finish.label'),
                        line: t('server.checking'),
                      }
                    : undefined
            }
            aside={
              step === 'finish' && attention.needed ? (
                <ServerAttentionPanel attention={attention} />
              ) : (step === 'live' || step === 'finish') && run.app ? (
                <AppLive name={run.app.name} since={run.app.at} qr />
              ) : undefined
            }
            continueLabel={
              isLast
                ? t('footer.finish')
                : returnTo
                  ? t('footer.backToInvite')
                  : skippable
                    ? t('footer.skipStep')
                    : isExtra
                      ? t('footer.done')
                      : step === 'extras'
                        ? t('footer.finishSetup')
                        : t('footer.continue')
            }
            tray={root ? <SetupTray /> : undefined}
            onFinish={isExtra ? () => goTo('finish') : undefined}
            onBack={onBack}
            onDismiss={
              index === 0
                ? () => {
                    end({ state: 'dismissed' })
                    onLeave()
                  }
                : undefined
            }
            onContinue={onContinue}
          >
            <CatchBoundary getResetKey={() => step} errorComponent={StepFailed}>
              <Suspense fallback={<Skeleton className="h-40 w-full" />}>
                <StepBody key={step} step={step} />
              </Suspense>
            </CatchBoundary>
          </OnboardingShell>
        </Stage>
      </div>
    </OnboardingFlowContext.Provider>
  )
}

/** OnboardingFlow is the first run screen; OnboardingEntry decides who gets it. */
export function OnboardingFlow({ onLeave }: { onLeave: () => void }) {
  const { t } = useTranslation('onboarding')
  const { data, isPending } = useMeOnboarding()
  const role = useRootAnswer()
  const leave = () => {
    leaveOnboarding()
    onLeave()
  }
  if (isPending)
    return (
      <Notice onSkip={leave}>
        <Skeleton className="h-64 w-full" />
      </Notice>
    )
  if (!onboardingActive(data)) return null
  if (role.failed)
    return (
      <Notice onSkip={leave}>
        <p role="alert" className="text-base text-destructive">
          {t('errors.role')}
        </p>
        <div>
          <Button type="button" variant="outline" onClick={role.retry}>
            {t('errors.retry')}
          </Button>
        </div>
      </Notice>
    )
  if (role.root === undefined)
    return (
      <Notice onSkip={leave}>
        <Skeleton className="h-64 w-full" />
      </Notice>
    )
  return <ActiveFlow onboarding={data} onLeave={onLeave} root={role.root} />
}
