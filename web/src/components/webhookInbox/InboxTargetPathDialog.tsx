import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useSetInboxHookPath, type InboxHook } from '../../queries/webhookInbox'

export function InboxTargetPathDialog({
  appName,
  hook,
  onClose,
}: {
  appName: string
  hook: InboxHook
  onClose: () => void
}) {
  const { t } = useTranslation('webhookInbox')
  const save = useSetInboxHookPath(appName)
  const [targetPath, setTargetPath] = useState(hook.target_path)

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t('path.title', { name: hook.name })}
      subtitle={t('path.subtitle')}
      focusBody
    >
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ id: hook.id, targetPath }, { onSuccess: onClose })
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor="inbox-target-path">{t('create.targetPath')}</Label>
          <Input
            id="inbox-target-path"
            required
            className="font-mono"
            value={targetPath}
            onChange={(e) => {
              setTargetPath(e.target.value)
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
            {t('path.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 05dbcf7bf8bf
