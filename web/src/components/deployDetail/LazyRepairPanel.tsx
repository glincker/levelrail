import { lazy, Suspense } from 'react'

// Split out so the deploy page chunk only loads the panel for a failed deploy.
const Panel = lazy(() =>
  import('./RepairPanel').then((m) => ({ default: m.RepairPanel })),
)

const RepoFix = lazy(() =>
  import('./RepoFixPanel').then((m) => ({ default: m.RepoFixPanel })),
)

export function LazyRepairPanel(props: { appName: string; deployId: string }) {
  return (
    <Suspense fallback={null}>
      <RepoFix {...props} />
      <Panel {...props} />
    </Suspense>
  )
}

// ref: be06c9ebea84
