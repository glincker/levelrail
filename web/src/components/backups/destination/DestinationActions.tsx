import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { DestinationCheck } from './useDestinationCheck'

/** DestinationActions is the Test then Save pair: Save waits for a pass, or is forced after a failure. */
export function DestinationActions({
  check,
  ready,
  onTest,
  saving,
  saveLabel,
  savingLabel,
  onSaveAnyway,
  formId,
}: Readonly<{
  check: DestinationCheck
  /** Every required detail is filled in. */
  ready: boolean
  /** Runs the test, or points at the detail that is still missing. */
  onTest: () => void
  saving: boolean
  saveLabel: string
  savingLabel: string
  onSaveAnyway: () => void
  /** Set when the buttons sit outside the form element. */
  formId?: string
}>) {
  const { t } = useTranslation('backups')
  const reason = check.failed
    ? t('destinationTest.needPass')
    : !check.passed
      ? t('destinationTest.needTest')
      : null
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={check.testing || saving}
          onClick={onTest}
        >
          {check.testing
            ? t('destinationTest.testing')
            : t('destinationTest.test')}
        </Button>
        <Button type="submit" form={formId} disabled={!check.passed || saving}>
          {saving ? savingLabel : saveLabel}
        </Button>
        {ready && check.failed ? (
          <Button
            type="button"
            variant="ghost"
            disabled={saving}
            onClick={onSaveAnyway}
          >
            {t('destinationTest.saveAnyway')}
          </Button>
        ) : null}
      </div>
      {reason ? (
        <p className="text-xs text-muted-foreground">{reason}</p>
      ) : null}
    </div>
  )
}

// ref: 011e024db2c8
