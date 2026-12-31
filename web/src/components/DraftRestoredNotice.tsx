import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertAction, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

// Shared banner for every create-resource step-2 form's draft-restore
// flow (see hooks/useFormDraft.ts): a saved draft is restored silently on
// mount, this just surfaces that it happened and offers a way back to a
// blank form.
export function DraftRestoredNotice({
  onDiscard,
  onDismiss,
}: {
  onDiscard: () => void
  onDismiss: () => void
}) {
  const { t } = useTranslation('common')
  return (
    <Alert>
      <AlertDescription>{t('draftNotice.restored')}</AlertDescription>
      <AlertAction className="flex items-center gap-1">
        <Button type="button" variant="outline" size="sm" onClick={onDiscard}>
          {t('draftNotice.discard')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          onClick={onDismiss}
          aria-label={t('draftNotice.dismiss')}
        >
          <XGlassIcon size="1.4em" />
        </Button>
      </AlertAction>
    </Alert>
  )
}
