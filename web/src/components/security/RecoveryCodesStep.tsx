import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter } from '@/components/ui/modal-shell'

function downloadCodes(codes: string[]) {
  const url = URL.createObjectURL(
    new Blob([`${codes.join('\n')}\n`], { type: 'text/plain' }),
  )
  const link = document.createElement('a')
  link.href = url
  // Named by host so sets from several servers do not get mixed up.
  link.download = `recovery-codes-${window.location.hostname}.txt`
  link.click()
  URL.revokeObjectURL(url)
}

interface RecoveryCodesStepProps {
  codes: string[]
  /** True after a close attempt, so the loss is spelled out before it happens. */
  closeWarning: boolean
  confirmLabel: string
  onClose: () => void
}

export function RecoveryCodesStep({
  codes,
  closeWarning,
  confirmLabel,
  onClose,
}: RecoveryCodesStepProps) {
  const { t } = useTranslation('settings')
  const { copied, copy } = useCopyToClipboard()
  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2 rounded-lg border border-input bg-muted/50 p-3 font-mono text-xs break-all">
        {codes.map((code) => (
          <span key={code}>{code}</span>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            copy(codes.join('\n'))
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" />
          ) : (
            <CopyGlassIcon size="1.4em" />
          )}
          {copied
            ? t('accountPage.twoFactor.copied')
            : t('accountPage.twoFactor.copyAll')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            downloadCodes(codes)
          }}
        >
          {t('accountPage.twoFactor.download')}
        </Button>
      </div>
      {closeWarning ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('accountPage.twoFactor.closeWarning')}
          </AlertDescription>
        </Alert>
      ) : null}
      <ModalFooter>
        <Button type="button" onClick={onClose}>
          {confirmLabel}
        </Button>
      </ModalFooter>
    </div>
  )
}

// ref: 1678239b9699
