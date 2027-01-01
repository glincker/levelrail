import type { ReactNode } from 'react'
import { LoadError } from '@/components/LoadError'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'

export interface FanOutPageProps {
  title: string
  description: string
  apps: { isPending: boolean; error: unknown; refetch: () => unknown }
  state: { pending: number; failed: number; retry: () => void }
  checking: string
  failedText: string
  retryText: string
  empty: boolean
  emptyIcon: ReactNode
  emptyTitle: string
  emptyDescription: string
  children: ReactNode
}

export function FanOutPage(props: Readonly<FanOutPageProps>) {
  const { apps, state, empty } = props
  const loading = apps.isPending || (empty && state.pending > 0)
  let body: ReactNode = props.children
  if (apps.error) {
    body = <LoadError error={apps.error} onRetry={() => void apps.refetch()} />
  } else if (loading) {
    body = <Skeleton className="h-32 w-full" />
  } else if (empty && state.failed === 0) {
    body = (
      <EmptyState
        icon={props.emptyIcon}
        title={props.emptyTitle}
        description={props.emptyDescription}
      />
    )
  }
  return (
    <PageTemplate title={props.title} description={props.description}>
      <div className="space-y-4">
        {state.pending > 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {props.checking}
          </p>
        ) : null}
        {state.failed > 0 ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {props.failedText}
              <Button size="sm" variant="outline" onClick={state.retry}>
                {props.retryText}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        {body}
      </div>
    </PageTemplate>
  )
}

// ref: 602360274793
