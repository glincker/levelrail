import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useUpdateTailscale,
  type TailscaleStatus,
} from '../../queries/tailscale'
import { tailscaleErrorText } from './tailscaleError'

const KEYS_URL = 'https://login.tailscale.com/admin/settings/keys'

/** Saves the auth key and starts the connection. The key is never read back. */
export function ConnectForm({
  settings,
}: Readonly<{ settings: TailscaleStatus }>) {
  const { t } = useTranslation('tailscale')
  const update = useUpdateTailscale()
  const [key, setKey] = useState('')
  const [hostname, setHostname] = useState(settings.hostname ?? '')
  const [tags, setTags] = useState(settings.tags.join(', '))
  const missing = !settings.key_saved && !key.trim()

  function submit(e: FormEvent) {
    e.preventDefault()
    if (missing) return
    update.mutate(
      {
        enabled: true,
        auth_key: key.trim() || undefined,
        hostname: hostname.trim(),
        tags: tags.split(/[\s,]+/).filter(Boolean),
      },
      {
        onSuccess: () => {
          setKey('')
          update.reset()
          toast.add({ title: t('form.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="space-y-3">
      <div className="grid items-end gap-3 @xl/page:grid-cols-[2fr_1fr_1fr_auto]">
        <Field>
          <FieldLabel htmlFor="tailscale-key">{t('form.key')}</FieldLabel>
          <Input
            id="tailscale-key"
            type="password"
            autoComplete="off"
            spellCheck={false}
            placeholder={settings.key_saved ? t('form.keyKept') : 'tskey-auth-'}
            value={key}
            onChange={(e) => setKey(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="tailscale-hostname">
            {t('form.hostname')}
          </FieldLabel>
          <Input
            id="tailscale-hostname"
            placeholder="levelrail" // i18n-ignore
            value={hostname}
            onChange={(e) => setHostname(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="tailscale-tags">{t('form.tags')}</FieldLabel>
          <Input
            id="tailscale-tags"
            placeholder="tag:server" // i18n-ignore
            value={tags}
            onChange={(e) => setTags(e.target.value)}
          />
        </Field>
        <Button type="submit" disabled={missing || update.isPending}>
          {update.isPending
            ? t('form.connecting')
            : settings.key_saved
              ? t('form.save')
              : t('form.connect')}
        </Button>
      </div>
      <a
        href={KEYS_URL}
        target="_blank"
        rel="noreferrer"
        className="inline-flex items-center gap-1 text-sm text-muted-foreground underline underline-offset-4"
      >
        {t('form.getKey')}
        <ExternalLinkGlassIcon size="1.2em" aria-hidden="true" />
      </a>
      {update.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {tailscaleErrorText(update.error, t('form.masterKey'))}
        </p>
      ) : null}
    </form>
  )
}
