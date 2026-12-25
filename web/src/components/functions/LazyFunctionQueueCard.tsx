import { lazy, Suspense } from 'react'

const Card = lazy(() =>
  import('./FunctionQueueCard').then((m) => ({ default: m.FunctionQueueCard })),
)

export function LazyFunctionQueueCard(
  props: Readonly<{ name: string; hideWhenIdle?: boolean }>,
) {
  return (
    <Suspense fallback={null}>
      <Card {...props} />
    </Suspense>
  )
}

// ref: f8a951a8e662
