import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { OnboardingEntry } from '../components/onboarding/OnboardingEntry'
import { leaveStage } from '../components/onboarding/stepTransition'
import { safeReturnPath } from '../lib/connectionState'
import { adoptRun } from '../lib/onboardingRun'

interface WelcomeSearch {
  /** The page a new account asked for before setup took over. */
  next?: string
  /** Answers brought along when the dashboard moved to a new address. */
  intent?: string
  app?: string
  at?: number
  /** Set by the Getting started task: reopen a finished or dismissed flow. */
  again?: '1'
}

export const Route = createFileRoute('/welcome')({
  validateSearch: (search: Record<string, unknown>): WelcomeSearch => {
    const next = safeReturnPath(search.next)
    return {
      ...(next ? { next } : {}),
      ...(typeof search.intent === 'string' ? { intent: search.intent } : {}),
      ...(typeof search.app === 'string' ? { app: search.app } : {}),
      ...(typeof search.at === 'number' ? { at: search.at } : {}),
      ...(search.again ? { again: '1' as const } : {}),
    }
  },
  beforeLoad: ({ search }) => adoptRun({ ...search }),
  component: WelcomePage,
})

function WelcomePage() {
  const navigate = useNavigate()
  const { next, again } = Route.useSearch()
  return (
    <OnboardingEntry
      reopen={again === '1'}
      onLeave={() =>
        leaveStage((viewTransition) =>
          navigate({ to: '/', href: next, viewTransition }),
        )
      }
    />
  )
}
