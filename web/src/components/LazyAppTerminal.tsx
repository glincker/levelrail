import { lazy, Suspense, type ComponentProps } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import type { AppTerminal as AppTerminalImpl } from './AppTerminal'

const AppTerminal = lazy(() =>
  import('./AppTerminal').then((m) => ({ default: m.AppTerminal })),
)

// xterm loads only when a terminal is actually on screen.
export function LazyAppTerminal(props: ComponentProps<typeof AppTerminalImpl>) {
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full rounded-lg" />}>
      <AppTerminal {...props} />
    </Suspense>
  )
}

// ref: d38f45f67118
