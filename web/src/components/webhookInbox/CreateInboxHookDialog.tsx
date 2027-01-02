import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import {
  INBOX_MODES,
  useCreateInboxHook,
  type InboxMode,
} from '../../queries/webhookInbox'

// Stripe, Slack and GitLab issue their own secret, so the field starts empty.
function generateSecret(mode: InboxMode): string {
  if (mode === 'stripe' || mode === 'slack' || mode === 'gitlab') return ''
  const bytes = crypto.getRandomValues(new Uint8Array(32))
  if (mode === 'standard-webhooks') {
    return `whsec_${btoa(String.fromCharCode(...bytes))}`
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

export function CreateInboxHookDialog({
  appName,
  onClose,
}: {
  appName: string
  onClose: () => void
}) {
  const { t } = useTranslation('webhookInbox')
  const create = useCreateInboxHook(appName)
  const [name, setName] = useState('')
  const [mode, setMode] = useState<InboxMode>('github')
  const [targetPath, setTargetPath] = useState('/')
  const [secret, setSecret] = useState(() => generateSecret('github'))
  const urlPath = create.data?.url_path
  const url = urlPath ? `${window.location.origin}${urlPath}` : ''

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      title={t(url ? 'created.title' : 'create.title')}
      subtitle={t(url ? 'created.subtitle' : 'create.subtitle')}
      keepOpenOnOutsidePress
      focusBody
    >
      {url ? (
        <div className="grid gap-4">
          {[
            { label: t('created.url'), value: url },
            { label: t('created.secret'), value: secret },
          ].map((row) => (
            <div key={row.label} className="space-y-1.5">
              <p className="text-sm font-medium">{row.label}</p>
              <div className="flex items-start gap-2">
                <code className="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">
                  {row.value}
                </code>
                <CopyButton
                  value={row.value}
                  aria-label={t('created.copy', { what: row.label })}
                />
              </div>
            </div>
          ))}
          <ModalFooter>
            <Button onClick={onClose}>{t('created.done')}</Button>
          </ModalFooter>
        </div>
      ) : (
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate({ name, mode, target_path: targetPath, secret })
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor="inbox-name">{t('create.name')}</Label>
            <Input
              id="inbox-name"
              required
              pattern="[a-z0-9][a-z0-9\-]{0,62}"
              title={t('create.nameHint')}
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="inbox-mode">{t('create.mode')}</Label>
            <NativeSelect
              id="inbox-mode"
              value={mode}
              onChange={(e) => {
                const next =
                  INBOX_MODES.find((m) => m === e.target.value) ?? 'github'
                setMode(next)
                setSecret(generateSecret(next))
              }}
            >
              {INBOX_MODES.map((m) => (
                <option key={m} value={m}>
                  {t(`mode.${m}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="inbox-path">{t('create.targetPath')}</Label>
            <Input
              id="inbox-path"
              required
              className="font-mono"
              value={targetPath}
              onChange={(e) => {
                setTargetPath(e.target.value)
              }}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="inbox-secret">{t('create.secret')}</Label>
            <Input
              id="inbox-secret"
              required
              minLength={16}
              maxLength={512}
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              value={secret}
              onChange={(e) => {
                setSecret(e.target.value)
              }}
            />
            <p className="text-xs text-muted-foreground">
              {t('create.secretHint')}
            </p>
          </div>
          {create.error ? (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {t('create.submit')}
            </Button>
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}

// ref: ed4c4c8124d7
