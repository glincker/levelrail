import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  useSetInboxHookSecret,
  type InboxHook,
} from '../../queries/webhookInbox'

export function InboxSecretDialog({
  appName,
  hook,
  onClose,
}: {
  appName: string
  hook: InboxHook
  onClose: () => void
}) {
  const { t } = useTranslation('webhookInbox')
  const save = useSetInboxHookSecret(appName)
  const [secret, setSecret] = useState('')

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t('secret.title', { name: hook.name })}
      subtitle={t('secret.subtitle')}
      focusBody
    >
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ id: hook.id, secret }, { onSuccess: onClose })
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor="inbox-new-secret">{t('create.secret')}</Label>
          <Input
            id="inbox-new-secret"
            type="password"
            required
            minLength={16}
            maxLength={512}
            autoComplete="off"
            value={secret}
            onChange={(e) => {
              setSecret(e.target.value)
            }}
          />
        </div>
        {save.error ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={save.isPending}>
            {t('secret.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: dba89bb07c37
