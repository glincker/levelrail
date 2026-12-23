import { lazy, Suspense, type ComponentProps } from 'react'
import { useIdlePreload } from '@/lib/lazyDialog'
import type { AddDomainsDialog as AddDomainsDialogImpl } from './AddDomainsDialog'
import {
  loadAddDomainsDialog,
  preloadAddDomainsDialog,
} from './addDomainsDialogLoader'

const AddDomainsDialog = lazy(loadAddDomainsDialog)

// Callers already mount this only while open, so it just defers the chunk.
export function LazyAddDomainsDialog(
  props: ComponentProps<typeof AddDomainsDialogImpl>,
) {
  useIdlePreload(preloadAddDomainsDialog)
  return (
    <Suspense fallback={null}>
      <AddDomainsDialog {...props} />
    </Suspense>
  )
}

// ref: 90205a61981c
