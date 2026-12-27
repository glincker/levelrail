import { useTranslation } from 'react-i18next'
import { ServerReadiness } from '../ServerReadiness'
import { UpgradePreflight } from '../UpgradePreflight'
import { MirrorHealthPanel } from './MirrorHealthPanel'

/** SafetyDetails is the full check list with its fixes, the server readiness test and the mirrors. */
export function SafetyDetails({
  onOpenRollback,
}: {
  onOpenRollback: () => void
}) {
  const { t } = useTranslation('updates')
  return (
    <div className="space-y-5">
      <UpgradePreflight
        hideEdgeGuidance
        hideNotes
        onOpenRollback={onOpenRollback}
      />
      <section className="space-y-3 border-t border-border pt-4">
        <h3 className="text-sm font-medium">{t('readiness.title')}</h3>
        <ServerReadiness />
      </section>
      <div className="border-t border-border pt-4">
        <MirrorHealthPanel />
      </div>
    </div>
  )
}

// ref: 68e5ebed3859
