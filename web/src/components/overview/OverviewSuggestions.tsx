import { useTranslation } from 'react-i18next'
import { SuggestionList } from '@/components/kit'
import { ModalShell } from '@/components/ui/modal-shell'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { DiagnosisFixes } from '../DiagnosisFixes'
import type { SuggestionDescriptor } from './suggestions'
import { toSuggestionItems, useSuggestionActions } from './useSuggestionActions'

export function OverviewSuggestions({
  app,
  descriptors,
  dismiss,
  latest,
  anchorId,
}: {
  app: AppDetail
  descriptors: SuggestionDescriptor[]
  dismiss: (id: string) => void
  latest?: DeployAttempt
  anchorId?: string
}) {
  const { t } = useTranslation('appOverview')
  const actions = useSuggestionActions(app, latest)
  if (descriptors.length === 0) return null
  return (
    <div id={anchorId}>
      {actions.confirmDialog}
      <SuggestionList
        items={toSuggestionItems(descriptors, actions, dismiss)}
      />
      <ModalShell
        open={actions.fixOpen}
        onOpenChange={actions.setFixOpen}
        size="md"
        title={t('suggestedFixes')}
        focusBody
      >
        <div className="grid gap-4">
          <DiagnosisFixes appName={app.name} deployId={latest?.id} />
        </div>
      </ModalShell>
    </div>
  )
}
