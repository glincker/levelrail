import { useEffect } from 'react'
import { isDialogOpen, isTypingTarget } from '@/lib/shortcuts'

interface Handlers {
  onOpenApp: () => void
  onCopyUrl: () => void
  onDeploy: () => void
}

/** Every key the overview handles; the hook and both help lists read this. */
export const OVERVIEW_SHORTCUTS = [
  { key: 'o', keys: ['o'], labelKey: 'openApp', run: 'onOpenApp' },
  { key: 'c', keys: ['c'], labelKey: 'copyUrl', run: 'onCopyUrl' },
  { key: 'D', keys: ['Shift', 'D'], labelKey: 'deploy', run: 'onDeploy' },
] as const
export function useOverviewHotkeys({
  onOpenApp,
  onCopyUrl,
  onDeploy,
}: Handlers) {
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.ctrlKey || e.metaKey || e.altKey) return
      if (isTypingTarget(e.target)) return
      if (isDialogOpen()) return
      const hit = OVERVIEW_SHORTCUTS.find((s) => s.key === e.key)
      if (hit) ({ onOpenApp, onCopyUrl, onDeploy })[hit.run]()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [onOpenApp, onCopyUrl, onDeploy])
}
