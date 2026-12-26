import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

export function HostWarnings({
  warnings,
  onContinue,
}: {
  warnings: string[]
  onContinue?: () => void
}) {
  const { t } = useTranslation('templates')
  return (
    <Alert>
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription className="space-y-2">
        <p className="font-medium text-foreground">{t('hostWarnings.title')}</p>
        <ul className="list-disc space-y-1 pl-4 break-words">
          {warnings.map((w) => (
            <li key={w}>{w}</li>
          ))}
        </ul>
        {onContinue ? (
          <Button type="button" size="sm" onClick={onContinue}>
            {t('hostWarnings.continue')}
          </Button>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: dfa949cf2644
