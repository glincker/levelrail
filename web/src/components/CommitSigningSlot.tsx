import { Suspense, lazy } from 'react'

// Lazy so the signing card stays out of the first-load bundle.
const CommitSigningCard = lazy(() =>
  import('./CommitSigningCard').then((m) => ({
    default: m.CommitSigningCard,
  })),
)

export function CommitSigningSlot({ appName }: { appName: string }) {
  return (
    <Suspense fallback={null}>
      <CommitSigningCard appName={appName} />
    </Suspense>
  )
}

// ref: 5290d9656c35
