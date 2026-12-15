import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { LayoutGridGlassIcon, ListGlassIcon } from '@thesvg/ui-react'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useViewMode } from '../../hooks/useViewMode'
import { isDialogOpen, isTypingTarget } from '../../lib/shortcuts'
import type { ViewMode, ViewSurface } from '../../lib/viewMode'

export const VIEW_TOGGLE_KEY = 'v'

// Dashboard or Canvas for one surface; hidden on phones and when canvas is off.
export function ViewModeSwitch({ surface }: { surface: ViewSurface }) {
  const { t } = useTranslation('canvas')
  const { mode, setMode, showSwitch } = useViewMode(surface)

  useEffect(() => {
    if (!showSwitch) return
    function onKey(e: KeyboardEvent) {
      if (e.key !== VIEW_TOGGLE_KEY) return
      if (e.ctrlKey || e.metaKey || e.altKey || e.repeat) return
      if (isTypingTarget(e.target) || isDialogOpen()) return
      setMode(mode === 'canvas' ? 'dashboard' : 'canvas')
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [showSwitch, mode, setMode])

  if (!showSwitch) return null
  return (
    <SegmentedControl<ViewMode>
      aria-label={t('viewSwitch.label')}
      value={mode}
      onValueChange={setMode}
      options={[
        {
          value: 'dashboard',
          label: t('viewSwitch.dashboard'),
          icon: <ListGlassIcon size="1.2em" aria-hidden="true" />,
        },
        {
          value: 'canvas',
          label: t('viewSwitch.canvas'),
          icon: <LayoutGridGlassIcon size="1.2em" aria-hidden="true" />,
        },
      ]}
    />
  )
}

// ref: 23a04e9a9677
