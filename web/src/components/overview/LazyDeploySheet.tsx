import { lazy, Suspense, type ComponentProps } from 'react'
import { useIdlePreload, useMountedOnce } from '@/lib/lazyDialog'
import type { DeploySheet as DeploySheetImpl } from './DeploySheet'
import { loadDeploySheet, preloadDeploySheet } from './deploySheetLoader'

const DeploySheet = lazy(loadDeploySheet)

// The sheet and its deploy form stay out of the page chunk until first opened.
export function LazyDeploySheet(props: ComponentProps<typeof DeploySheetImpl>) {
  const mounted = useMountedOnce(props.tab !== null)
  useIdlePreload(preloadDeploySheet)
  if (!mounted) return null
  return (
    <Suspense fallback={null}>
      <DeploySheet {...props} />
    </Suspense>
  )
}

// ref: 8151c97ce752
