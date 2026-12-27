import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

// Deploying over an existing name replaces its services, so say so first.
export function ComposeNameTakenNotice({
  name,
  services,
  onUse,
}: {
  name: string
  services: number
  onUse: (name: string) => void
}) {
  const { t } = useTranslation('compose')
  const other = `${name.slice(0, 61)}-2`
  return (
    <Alert>
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription>
        <span>{t('wizard.nameTaken.message', { name, services })}</span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="mt-2 h-auto max-w-full py-1 break-all whitespace-normal"
          onClick={() => {
            onUse(other)
          }}
        >
          {t('wizard.nameTaken.use', { name: other })}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

// ref: 0b3cbdfff264
