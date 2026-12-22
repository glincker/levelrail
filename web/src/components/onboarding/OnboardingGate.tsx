import { lazy, Suspense, useState } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { useMeOnboarding } from '../../queries/meOnboarding'

// Loaded only when the flow is actually shown, so finished accounts never fetch it.
const OnboardingModal = lazy(() =>
  import('./OnboardingModal').then((m) => ({ default: m.OnboardingModal })),
)

/** OnboardingGate opens the flow over any page for a new account; /welcome renders its own. */
export default function OnboardingGate() {
  const path = useRouterState({ select: (s) => s.location.pathname })
  const { data } = useMeOnboarding()
  // Latched so a state change mid-flow does not unmount it; closing lasts for the session.
  const [shown, setShown] = useState<'idle' | 'open' | 'closed'>('idle')
  // /welcome renders its own modal, so visiting it ends the gate for the session.
  if (path === '/welcome' && shown !== 'closed') setShown('closed')
  else if (shown === 'idle' && data?.enabled && data.auto_open) setShown('open')
  if (shown !== 'open' || path === '/welcome') return null
  return (
    <Suspense fallback={null}>
      <OnboardingModal onClose={() => setShown('closed')} />
    </Suspense>
  )
}

// ref: 7b6994520d24
