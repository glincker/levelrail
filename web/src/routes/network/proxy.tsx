import { createFileRoute, useRouter } from '@tanstack/react-router'
import { networkProxyQueryOptions } from '../../queries/networkProxy'
import { ProxyPageView } from '../../components/proxy/ProxyPageView'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '../../components/LoadError'

export const Route = createFileRoute('/network/proxy')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(networkProxyQueryOptions()),
  component: ProxyPage,
  pendingComponent: ProxyPagePending,
  errorComponent: ProxyPageError,
})

function ProxyPage() {
  return <ProxyPageView />
}

function ProxyPagePending() {
  return (
    <div className="space-y-4" aria-hidden="true">
      <Skeleton className="h-62 w-full rounded-2xl" />
      <Skeleton className="h-10 w-full max-w-2xl" />
      <div className="space-y-2">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} className="h-10 w-full" />
        ))}
      </div>
    </div>
  )
}

function ProxyPageError({ error }: { error: unknown }) {
  const router = useRouter()
  return <LoadError error={error} onRetry={() => void router.invalidate()} />
}
