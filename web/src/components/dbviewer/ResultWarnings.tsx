import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

/** Server warnings for one result, shown above the grid. Renders nothing when empty. */
export function ResultWarnings({ warnings }: { warnings?: string[] }) {
  const { t } = useTranslation('databases')
  if (!warnings || warnings.length === 0) return null
  return (
    <Alert variant="warning">
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertTitle>{t('viewer.grid.warningsTitle')}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-1 pl-5">
          {warnings.map((w) => (
            <li key={w}>{w}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}
