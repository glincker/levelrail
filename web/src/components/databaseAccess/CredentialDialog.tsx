import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import type { DatabaseCredential } from '../../types/databaseAccess'
import { formatDateTime } from '@/lib/formatDate'

function CopyField({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('databaseAccess')
  const [copied, setCopied] = useState(false)

  function copy() {
    void copyText(value, () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    })
  }

  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      <div className="flex items-start gap-2">
        <code className="min-w-0 flex-1 break-all rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
          {value}
        </code>
        <Button
          variant="outline"
          size="sm"
          onClick={copy}
          aria-label={`${t('credential.copy')} ${label}`}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" aria-hidden="true" />
          ) : (
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          )}
          {copied ? t('credential.copied') : t('credential.copy')}
        </Button>
      </div>
    </div>
  )
}

/** CredentialDialog shows a freshly issued login exactly once. Closing it discards the password for good. */
export function CredentialDialog({
  credential,
  onClose,
}: {
  credential: DatabaseCredential | null
  onClose: () => void
}) {
  const { t } = useTranslation('databaseAccess')
  return (
    <ModalShell
      open={credential !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      focusBody
      keepOpenOnOutsidePress={credential !== null}
    >
      <div className="grid gap-4">
        {credential ? (
          <>
            <ModalHeader>
              <DialogTitle>{t('credential.title')}</DialogTitle>
              <DialogDescription>
                {t('credential.description')}
              </DialogDescription>
            </ModalHeader>
            <div className="space-y-3">
              <CopyField
                label={t('credential.username')}
                value={credential.username}
              />
              <CopyField
                label={t('credential.password')}
                value={credential.password}
              />
              <CopyField
                label={t('credential.fromApps')}
                value={credential.internal_url}
              />
              {credential.external_url ? (
                <div className="space-y-1">
                  <CopyField
                    label={t('credential.fromOutside')}
                    value={credential.external_url}
                  />
                  <p className="text-xs text-muted-foreground">
                    {credential.external_note}
                  </p>
                </div>
              ) : null}
              {credential.expires_at ? (
                <p className="text-xs text-muted-foreground">
                  {t('credential.expires', {
                    when: formatDateTime(new Date(credential.expires_at)),
                  })}
                </p>
              ) : null}
              {credential.sslmode === 'require' ? (
                <p className="text-xs text-muted-foreground">
                  {t('credential.tlsNote')}
                </p>
              ) : null}
            </div>
            <ModalFooter>
              <Button onClick={onClose}>{t('credential.done')}</Button>
            </ModalFooter>
          </>
        ) : null}
      </div>
    </ModalShell>
  )
}
