import { lazy, Suspense, type ComponentProps } from 'react'
import { useIdlePreload, useMountedOnce } from '@/lib/lazyDialog'
import type { PromoteAppDialog as PromoteAppDialogImpl } from './PromoteAppDialog'
import {
  loadPromoteAppDialog,
  preloadPromoteAppDialog,
} from './promoteAppDialogLoader'

const PromoteAppDialog = lazy(loadPromoteAppDialog)

// Only controlled use (hidden trigger) is lazy; the promote form loads on first open.
export function LazyPromoteAppDialog(
  props: ComponentProps<typeof PromoteAppDialogImpl>,
) {
  const mounted = useMountedOnce(props.control?.open ?? false)
  useIdlePreload(preloadPromoteAppDialog)
  if (!mounted) return null
  return (
    <Suspense fallback={null}>
      <PromoteAppDialog {...props} />
    </Suspense>
  )
}

// ref: e17a8e484bb2
