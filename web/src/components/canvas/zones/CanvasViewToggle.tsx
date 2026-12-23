import { SegmentedControl } from '@/components/ui/segmented-control'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import type { CanvasZonesView } from './useCanvasZonesView'

export function CanvasViewToggle({
  view,
  onChange,
}: {
  view: CanvasZonesView
  onChange: (view: CanvasZonesView) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  return (
    <SegmentedControl<CanvasZonesView>
      aria-label={t('zones.viewLabel')}
      value={view}
      onValueChange={onChange}
      className="bg-background shadow-md max-sm:h-11"
      options={[
        { value: 'overview', label: t('zones.viewOverview') },
        { value: 'map', label: t('zones.viewMap') },
        { value: 'servers', label: t('zones.viewServers') },
      ]}
    />
  )
}

// ref: 7d48d4d1c886
