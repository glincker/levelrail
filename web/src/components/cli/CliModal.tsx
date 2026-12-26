import { lazy, Suspense } from 'react'
import { useIdlePreload, useMountedOnce } from '@/lib/lazyDialog'
import { useCliModalOpen } from '../../lib/cliModalStore'

const loadDialog = () => import('./CliModalDialog')
const CliModalDialog = lazy(loadDialog)
const preloadDialog = () => void loadDialog()

// Mounted once in the app header so the shortcut and palette entry can open
// it even while the header badge is hidden. The dialog loads on demand.
export function CliModal() {
  const open = useCliModalOpen()
  const mounted = useMountedOnce(open)
  useIdlePreload(preloadDialog)
  if (!mounted) return null
  return (
    <Suspense fallback={null}>
      <CliModalDialog open={open} />
    </Suspense>
  )
}
