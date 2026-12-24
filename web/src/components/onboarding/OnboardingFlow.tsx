import { Suspense, lazy, useState } from 'react'
import { CatchBoundary, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button, buttonVariants } from '@/components/ui/button'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  OnboardingTransitionError,
  onboardingActive,
  useMeOnboarding,
  useResetOnboarding,
  useSetOnboarding,
  type MeOnboarding,
  type OnboardingUpdate,
} from '../../queries/meOnboarding'
import { FinishStep } from './FinishStep'
import {
  ADMIN_STEPS,
  MEMBER_STEPS,
  SKIPPABLE_STEPS,
  stepIndex,
} from './onboardingSteps'
import { OnboardingShell } from './OnboardingShell'
import type { OnboardingStepId } from './onboardingSteps'
import { PreferencesStep } from './PreferencesStep'
import { ProfileStep } from './ProfileStep'
import { TourStep } from './TourStep'
import { useStepDone } from './useStepDone'

const UsageStep = lazy(() => import('./UsageStep'))
const ServerCheckStep = lazy(() => import('./ServerCheckStep'))
const AddressStep = lazy(() => import('./AddressStep'))
const SigninStep = lazy(() => import('./SigninStep'))
const EmailStep = lazy(() => import('./EmailStep'))
const BackupsStep = lazy(() => import('./BackupsStep'))

function useOnboardingUpdate(onLeave: () => void) {
  const { t } = useTranslation('onboarding')
  const set = useSetOnboarding()
  const send = (update: OnboardingUpdate, leave = false) => {
    set.mutate(update, {
      onSuccess: () => {
        if (leave) onLeave()
      },
      onError: (e) => {
        toast.add({
          title:
            e instanceof OnboardingTransitionError
              ? t('errors.transition')
              : t('errors.save'),
          type: 'error',
        })
      },
    })
  }
  return { send, busy: set.isPending }
}

function StepBody({ step }: { step: OnboardingStepId }) {
  switch (step) {
    case 'profile':
      return <ProfileStep />
    case 'preferences':
      return <PreferencesStep />
    case 'usage':
      return <UsageStep />
    case 'server':
      return <ServerCheckStep />
    case 'address':
      return <AddressStep />
    case 'signin':
      return <SigninStep />
    case 'email':
      return <EmailStep />
    case 'backups':
      return <BackupsStep />
    case 'tour':
      return <TourStep />
    case 'finish':
      return <FinishStep />
  }
}

function StepFailed() {
  const { t } = useTranslation('onboarding')
  return (
    <p role="alert" className="text-sm text-destructive">
      {t('errors.step')}
    </p>
  )
}

function RoleFailed({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation('onboarding')
  return (
    <div role="alert" className="max-w-xl space-y-3">
      <p className="text-sm text-destructive">{t('errors.role')}</p>
      <Button type="button" variant="outline" onClick={onRetry}>
        {t('errors.retry')}
      </Button>
    </div>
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
  const { send, busy } = useOnboardingUpdate(onLeave)
  // Only picks what is shown: each step's own endpoints enforce root or write access.
  const steps = root ? ADMIN_STEPS : MEMBER_STEPS
  const [index, setIndex] = useState(() =>
    stepIndex(steps, onboarding.current_step),
  )
  const last = steps.length - 1
  const stepAt = (i: number) => steps[i] ?? 'profile'

  const go = (to: number) => {
    setIndex(to)
    send({ state: 'in_progress', current_step: stepAt(to) })
  }

  const step = stepAt(index)
  const done = useStepDone(root)
  const skippable = SKIPPABLE_STEPS.includes(step) && !done.has(step)
  return (
    <OnboardingShell
      steps={steps}
      index={index}
      busy={busy}
      done={done}
      onSelect={go}
      quietContinue={skippable || (root && step === 'finish')}
      continueLabel={
        index === last
          ? t('footer.finish')
          : skippable
            ? t('footer.skipStep')
            : undefined
      }
      onBack={() => go(Math.max(0, index - 1))}
      onSkip={() =>
        send({ state: 'snoozed', current_step: stepAt(index) }, true)
      }
      onDismiss={() => send({ state: 'dismissed' }, true)}
      onContinue={() => {
        if (index === last) send({ state: 'completed' }, true)
        else go(index + 1)
      }}
    >
      <div data-last-step={index === last ? '' : undefined}>
        <CatchBoundary getResetKey={() => step} errorComponent={StepFailed}>
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <StepBody step={step} />
          </Suspense>
        </CatchBoundary>
      </div>
    </OnboardingShell>
  )
}

function Closed() {
  const { t } = useTranslation('onboarding')
  const reset = useResetOnboarding()
  return (
    <div className="max-w-xl space-y-3">
      <p className="text-sm text-muted-foreground">{t('closed.body')}</p>
      <div className="flex gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={reset.isPending}
          onClick={() => reset.mutate()}
        >
          {t('closed.restart')}
        </Button>
        <Link to="/" className={buttonVariants({ variant: 'ghost' })}>
          {t('closed.dashboard')}
        </Link>
      </div>
    </div>
  )
}

function Unavailable() {
  const { t } = useTranslation('onboarding')
  return (
    <div className="max-w-xl space-y-3">
      <p className="text-sm text-muted-foreground">{t('unavailable.body')}</p>
      <Link to="/" className={buttonVariants({ variant: 'outline' })}>
        {t('closed.dashboard')}
      </Link>
    </div>
  )
}

/** OnboardingFlow is the flow body. A missing route or a disabled flow shows a plain pointer back to the dashboard. */
export function OnboardingFlow({ onLeave }: { onLeave: () => void }) {
  const { data, isPending } = useMeOnboarding()
  const role = useRootAnswer()
  if (isPending) return <Skeleton className="h-64 w-full" />
  if (!onboardingActive(data)) return <Unavailable />
  if (data.state === 'completed' || data.state === 'dismissed') {
    return <Closed />
  }
  if (role.failed) return <RoleFailed onRetry={role.retry} />
  if (role.root === undefined) return <Skeleton className="h-64 w-full" />
  return <ActiveFlow onboarding={data} onLeave={onLeave} root={role.root} />
}
