import { useRouterState } from '@tanstack/react-router'
import { useIsMobile } from '@/hooks/use-mobile'
import { useShellMode } from '../../hooks/useViewMode'

// Canvas shell plus the project Architecture tab on a desktop screen: the map owns the viewport.
export function useCanvasImmersive(projectId: string | undefined): boolean {
  const canvasShell = useShellMode().mode === 'canvas'
  const isMobile = useIsMobile()
  const onArchitecture = useRouterState({
    select: (s) => {
      const tab = (s.location.search as Record<string, unknown>).tab
      return (
        projectId !== undefined &&
        s.location.pathname.replace(/\/$/, '') === `/projects/${projectId}` &&
        (tab === undefined || tab === '' || tab === 'architecture')
      )
    },
  })
  return canvasShell && !isMobile && onArchitecture
}

// ref: f292fde95a59
