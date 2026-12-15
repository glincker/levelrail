import { lazy, Suspense, type ComponentProps } from 'react'
import { isCloudflareRow } from '../../lib/cloudflareSource'

// Cloudflare-only UI loads on demand so the Domains chunk stays small.
const Bar = lazy(() =>
  import('./SourceFilterBar').then((m) => ({ default: m.SourceFilterBar })),
)
const Badge = lazy(() =>
  import('./CloudflareBadge').then((m) => ({ default: m.CloudflareBadge })),
)
const Apex = lazy(() =>
  import('./CloudflareApexActions').then((m) => ({
    default: m.CloudflareApexActions,
  })),
)
const Reach = lazy(() =>
  import('./CloudflareReachNote').then((m) => ({
    default: m.CloudflareReachNote,
  })),
)

export function LazySourceFilterBar(props: ComponentProps<typeof Bar>) {
  if (!props.connected) return null
  return (
    <Suspense fallback={null}>
      <Bar {...props} />
    </Suspense>
  )
}

export function LazyCloudflareBadge(props: ComponentProps<typeof Badge>) {
  if (!isCloudflareRow(props.row)) return null
  return (
    <Suspense fallback={null}>
      <Badge {...props} />
    </Suspense>
  )
}

export function LazyCloudflareReachNote(props: ComponentProps<typeof Reach>) {
  return (
    <Suspense fallback={null}>
      <Reach {...props} />
    </Suspense>
  )
}

export function LazyCloudflareApexActions(props: ComponentProps<typeof Apex>) {
  return (
    <Suspense fallback={null}>
      <Apex {...props} />
    </Suspense>
  )
}
