import { lazy, Suspense } from 'react'
import { Skeleton } from '@/components/ui/skeleton'

const Actions = lazy(() =>
  import('./ConnectedDatabaseActions').then((m) => ({
    default: m.ConnectedDatabaseActions,
  })),
)

export function LazyConnectedDatabaseActions({
  databaseName,
}: Readonly<{ databaseName: string }>) {
  return (
    <Suspense fallback={<Skeleton className="h-8 w-48" />}>
      <Actions databaseName={databaseName} />
    </Suspense>
  )
}

// ref: b5a3a430db8c
