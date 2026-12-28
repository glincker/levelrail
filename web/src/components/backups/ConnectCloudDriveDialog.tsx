import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { BackupProviderTile } from '../BackupProviderTile'
import { PROVIDER_LABEL } from '../backupTargetProvider'
import {
  useFinishCloudConnect,
  useStartCloudConnect,
  type CloudConnectStarted,
} from '../../queries/cloudDrive'
import type { CloudProvider } from '../../types/backupTarget'

const PROVIDERS: CloudProvider[] = ['gdrive', 'dropbox', 'onedrive']

const EMPTY = { name: '', folder: '', clientId: '', clientSecret: '' }

export function ConnectCloudDriveDialog({
  target,
}: Readonly<{
  target?: { id: string; name: string; provider: CloudProvider }
}>) {
  const { t } = useTranslation('cloudDrive')
  const [open, setOpen] = useState(false)
  const [provider, setProvider] = useState<CloudProvider>(
    target?.provider ?? 'gdrive',
  )
  const [form, setForm] = useState(EMPTY)
  const [code, setCode] = useState('')
  const [started, setStarted] = useState<CloudConnectStarted | null>(null)
  const start = useStartCloudConnect()
  const finish = useFinishCloudConnect()

  const change = (next: boolean) => {
    setOpen(next)
    if (!next) {
      setForm(EMPTY)
      setCode('')
      setStarted(null)
      start.reset()
      finish.reset()
    }
  }

  const ready =
    (target !== undefined || form.name.trim() !== '') &&
    form.clientId.trim() !== '' &&
    (provider === 'onedrive' || form.clientSecret.trim() !== '')

  const onStart = () => {
    start.mutate(
      {
        provider,
        name: target?.name ?? form.name.trim(),
        target_id: target?.id,
        folder: form.folder.trim(),
        client_id: form.clientId.trim(),
        client_secret: form.clientSecret.trim(),
      },
      { onSuccess: setStarted },
    )
  }

  const onFinish = () => {
    if (!started) return
    finish.mutate(
      { session: started.session, code: code.trim() },
      {
        onSuccess: (out) => {
          if (out.status !== 'connected') return
          toast.add({ title: t('connected'), type: 'success' })
          change(false)
        },
      },
    )
  }

  const field = (key: keyof typeof EMPTY, type = 'text') => (
    <Field>
      <FieldLabel htmlFor={`cloud-${key}`}>{t(key)}</FieldLabel>
      <Input
        id={`cloud-${key}`}
        type={type}
        autoComplete="off"
        value={form[key]}
        onChange={(e) => {
          setForm((f) => ({ ...f, [key]: e.target.value }))
        }}
      />
    </Field>
  )

  const error = start.error ?? finish.error

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size={target ? 'sm' : undefined}
        onClick={() => {
          change(true)
        }}
      >
        {target ? t('reconnect') : t('open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={change}
        size="md"
        logo={
          <BackupProviderTile
            provider={provider}
            label={PROVIDER_LABEL[provider]}
          />
        }
        title={target ? t('reconnectTitle', { name: target.name }) : t('title')}
        subtitle={t('subtitle')}
      >
        <div className="space-y-4">
          {started ? (
            <div className="space-y-3 text-sm">
              <a
                href={started.url}
                target="_blank"
                rel="noreferrer"
                className="font-medium underline break-all"
              >
                {t('approve')}
              </a>
              {started.user_code && (
                <p>
                  {t('enterCode')}{' '}
                  <code className="rounded bg-muted px-2 py-1 font-mono text-base">
                    {started.user_code}
                  </code>
                </p>
              )}
              {started.paste_code && (
                <Field>
                  <FieldLabel htmlFor="cloud-code">{t('pasteCode')}</FieldLabel>
                  <Input
                    id="cloud-code"
                    autoComplete="off"
                    value={code}
                    onChange={(e) => {
                      setCode(e.target.value)
                    }}
                  />
                </Field>
              )}
              {finish.data?.status === 'pending' && (
                <p role="status" className="text-muted-foreground">
                  {t('pending')}
                </p>
              )}
            </div>
          ) : (
            <>
              <Field>
                <FieldLabel htmlFor="cloud-provider">
                  {t('provider')}
                </FieldLabel>
                <Select
                  disabled={target !== undefined}
                  value={provider}
                  onValueChange={(v) => {
                    setProvider(v as CloudProvider)
                  }}
                >
                  <SelectTrigger id="cloud-provider">
                    <SelectValue>{PROVIDER_LABEL[provider]}</SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    {PROVIDERS.map((p) => (
                      <SelectItem key={p} value={p}>
                        <BackupProviderTile
                          provider={p}
                          label={PROVIDER_LABEL[p]}
                        />
                        {PROVIDER_LABEL[p]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <p className="text-sm text-muted-foreground">
                {t(`help.${provider}`)}
              </p>
              {target ? null : field('name')}
              {target ? null : field('folder')}
              {field('clientId')}
              {field('clientSecret', 'password')}
            </>
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error.message}
            </p>
          )}
        </div>
        <ModalFooter>
          {started ? (
            <Button
              type="button"
              disabled={
                finish.isPending || (started.paste_code && !code.trim())
              }
              onClick={onFinish}
            >
              {t('finish')}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={!ready || start.isPending}
              onClick={onStart}
            >
              {t('start')}
            </Button>
          )}
        </ModalFooter>
      </ModalShell>
    </>
  )
}

// ref: c461f1d744d5
