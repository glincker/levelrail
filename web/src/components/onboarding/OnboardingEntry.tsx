import { Suspense, lazy, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button, buttonVariants } from '@/components/ui/button'
import { PageSpinner } from '@/components/ui/page-spinner'
import { leaveOnboarding } from '../../lib/onboardingTakeover'
import {
  onboardingActive,
  useMeOnboarding,
  useResetOnboarding,
} from '../../queries/meOnboarding'
import { LoginShell } from '../LoginShell'

const OnboardingFlow = lazy(() =>
  import('./OnboardingFlow').then((m) => ({ default: m.OnboardingFlow })),
)

function Notice({ body, children }: { body: string; children: ReactNode }) {
  const { t } = useTranslation('onboarding')
  return (
    <LoginShell title={t('page.title')}>
      <p className="text-base text-muted-foreground">{body}</p>
      <div className="flex flex-wrap gap-2">{children}</div>
    </LoginShell>
  )
}

/** OnboardingEntry loads the first run only for an account that still needs it; anyone else gets a plain pointer. */
export function OnboardingEntry({ onLeave }: { onLeave: () => void }) {
  const { t } = useTranslation('onboarding')
  const { data, isPending } = useMeOnboarding()
  const reset = useResetOnboarding()
  const active = onboardingActive(data)
  const needed =
    active && data.state !== 'completed' && data.state !== 'dismissed'
  // Finishing saves "completed" while the way out still plays, so an open flow stays until it leaves.
  const [open, setOpen] = useState(false)
  if (needed && !open) setOpen(true)

  if (isPending) return <PageSpinner />
  if (needed || open)
    return (
      <Suspense fallback={<PageSpinner />}>
        <OnboardingFlow onLeave={onLeave} />
      </Suspense>
    )
  if (!active)
    return (
      <Notice body={t('unavailable.body')}>
        <Link to="/" className={buttonVariants()} onClick={leaveOnboarding}>
          {t('closed.dashboard')}
        </Link>
      </Notice>
    )
  return (
    <Notice body={t('closed.body')}>
      <Link to="/" className={buttonVariants()}>
        {t('closed.dashboard')}
      </Link>
      <Button
        type="button"
        variant="outline"
        disabled={reset.isPending}
        onClick={() => reset.mutate()}
      >
        {t('closed.restart')}
      </Button>
    </Notice>
  )
}

// ref: ec4172f4d10c
