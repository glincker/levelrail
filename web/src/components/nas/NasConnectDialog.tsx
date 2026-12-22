import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { SecretInput } from '@/components/ui/secret-input'
import { useSaveNasSnmp, type NasSnmpHost } from '../../queries/nas'

const AUTH = ['sha', 'sha256', 'sha512']
const PRIV = ['aes', 'aes256']
const MIN_PASSPHRASE = 8

export function NasConnectDialog({
  host,
  current,
  onClose,
  onSaved,
}: Readonly<{
  host: string
  current?: NasSnmpHost
  onClose: () => void
  onSaved: (host: string) => void
}>) {
  const { t } = useTranslation('nas')
  const formId = useId()
  const save = useSaveNasSnmp()
  const [form, setForm] = useState({
    host,
    port: String(current?.port ?? 161),
    username: current?.username ?? '',
    auth_protocol: current?.auth_protocol ?? 'sha',
    priv_protocol: current?.priv_protocol ?? 'aes',
    auth_password: '',
    priv_password: '',
  })
  const set = (key: keyof typeof form) => (value: string) => {
    setForm((f) => ({ ...f, [key]: value }))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate(
      { ...form, port: Number(form.port) || undefined },
      {
        onSuccess: (saved) => {
          onSaved(saved.host)
          onClose()
        },
      },
    )
  }

  const text = (
    key: 'host' | 'port' | 'username',
    props: React.ComponentProps<'input'>,
  ) => (
    <Field>
      <FieldLabel>{t(`connect.${key}`)}</FieldLabel>
      <Input
        {...props}
        value={form[key]}
        onChange={(e) => set(key)(e.target.value)}
      />
    </Field>
  )
  const secret = (key: 'auth_password' | 'priv_password') => (
    <Field>
      <FieldLabel>{t(`connect.${key}`)}</FieldLabel>
      <SecretInput
        required={!current}
        minLength={MIN_PASSPHRASE}
        hasExistingValue={Boolean(current)}
        value={form[key]}
        onChange={(e) => set(key)(e.target.value)}
      />
    </Field>
  )
  const select = (key: 'auth_protocol' | 'priv_protocol', values: string[]) => (
    <Field>
      <FieldLabel>{t(`connect.${key}`)}</FieldLabel>
      <NativeSelect
        value={form[key]}
        onChange={(e) => set(key)(e.target.value)}
      >
        {values.map((v) => (
          <option key={v} value={v}>
            {v.toUpperCase()}
          </option>
        ))}
      </NativeSelect>
    </Field>
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('connect.title')}
      subtitle={t('connect.subtitle')}
    >
      <form id={formId} onSubmit={submit} className="grid gap-3 sm:grid-cols-2">
        {text('host', {
          required: true,
          readOnly: Boolean(current),
          autoComplete: 'off',
          placeholder: '192.168.1.20',
        })}
        {text('port', { type: 'number', min: 1, max: 65535 })}
        {text('username', { required: true, autoComplete: 'off' })}
        <div className="hidden sm:block" />
        {secret('auth_password')}
        {select('auth_protocol', AUTH)}
        {secret('priv_password')}
        {select('priv_protocol', PRIV)}
        <p className="text-xs text-muted-foreground sm:col-span-2">
          {t('connect.steps')}
        </p>
        {save.error ? (
          <FieldError className="sm:col-span-2">
            {save.error.message}
          </FieldError>
        ) : null}
      </form>
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button type="submit" form={formId} disabled={save.isPending}>
          {t(save.isPending ? 'connect.saving' : 'connect.save')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
