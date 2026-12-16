import { lazy, Suspense } from 'react'

// The switcher renders only with two or more teams, so its select code stays off the first load.
const TeamSwitcher = lazy(() =>
  import('./TeamSwitcher').then((m) => ({ default: m.TeamSwitcher })),
)

export function LazyTeamSwitcher() {
  return (
    <Suspense fallback={null}>
      <TeamSwitcher />
    </Suspense>
  )
}

// ref: b74e0e818f5d
