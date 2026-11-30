import { useTranslation } from 'react-i18next'
import { WarningsBanner } from '../WarningsBanner'

/** Server warnings for one result, shown above the grid. Renders nothing when empty. */
export function ResultWarnings({ warnings }: { warnings?: string[] }) {
  const { t } = useTranslation('databases')
  return (
    <WarningsBanner
      title={t('viewer.grid.warningsTitle')}
      warnings={warnings}
    />
  )
}
