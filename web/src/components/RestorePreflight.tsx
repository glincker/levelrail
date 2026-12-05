import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useRestorePreflight,
  type RestorePreflightInput,
  type RestorePreflightResult,
} from '../queries/restorePreflight'
import { formatBytes } from '../lib/format'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Textarea } from './ui/textarea'
import { Alert, AlertDescription } from './ui/alert'
import { Field, FieldGroup, FieldLabel } from './ui/field'

type TextKey = Exclude<keyof RestorePreflightInput, 'path_style' | 'identity'>

const FIELDS = [
  { name: 'setup_token', label: 'setupToken', secret: true, required: true },
  { name: 'endpoint', label: 'endpoint', secret: false, required: false },
  { name: 'region', label: 'region', secret: false, required: false },
  { name: 'bucket', label: 'bucket', secret: false, required: true },
  { name: 'prefix', label: 'prefix', secret: false, required: false },
  {
    name: 'access_key_id',
    label: 'accessKeyId',
    secret: false,
    required: true,
  },
  {
    name: 'secret_access_key',
    label: 'secretAccessKey',
    secret: true,
    required: true,
  },
] as const satisfies readonly {
  name: TextKey
  label: string
  secret: boolean
  required: boolean
}[]

export default function RestorePreflight({
  initialSetupToken,
  onBack,
}: {
  initialSetupToken: string
  onBack: () => void
}) {
  const { t } = useTranslation('restoreSetup')
  const check = useRestorePreflight()
  const [form, setForm] = useState<RestorePreflightInput>({
    setup_token: initialSetupToken,
    endpoint: '',
    region: '',
    bucket: '',
    prefix: '',
    access_key_id: '',
    secret_access_key: '',
    path_style: false,
    identity: '',
  })

  return (
    <div className="mt-4 space-y-4">
      <div className="space-y-1">
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('intro')}</p>
      </div>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          check.mutate(form)
        }}
      >
        <FieldGroup>
          {FIELDS.map((f) => (
            <Field key={f.name}>
              <FieldLabel htmlFor={`restore-${f.name}`}>
                {t(f.label)}
              </FieldLabel>
              <Input
                id={`restore-${f.name}`}
                type={f.secret ? 'password' : 'text'}
                autoComplete="off"
                spellCheck={false}
                required={f.required}
                value={form[f.name]}
                onChange={(e) => setForm({ ...form, [f.name]: e.target.value })}
              />
            </Field>
          ))}
          <Field>
            <FieldLabel htmlFor="restore-identity">{t('identity')}</FieldLabel>
            <Textarea
              id="restore-identity"
              autoComplete="off"
              spellCheck={false}
              required
              rows={2}
              className="font-mono [-webkit-text-security:disc]"
              value={form.identity}
              onChange={(e) => setForm({ ...form, identity: e.target.value })}
            />
          </Field>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={form.path_style}
              onChange={(e) =>
                setForm({ ...form, path_style: e.target.checked })
              }
            />
            {t('pathStyle')}
          </label>
        </FieldGroup>
        {check.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{check.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <Button type="submit" className="w-full" disabled={check.isPending}>
          {check.isPending ? t('checking') : t('submit')}
        </Button>
      </form>
      {check.data ? <PreflightResult result={check.data} /> : null}
      <Button type="button" variant="link" className="w-full" onClick={onBack}>
        {t('back')}
      </Button>
    </div>
  )
}

function PreflightResult({ result }: { result: RestorePreflightResult }) {
  const { t } = useTranslation('restoreSetup')
  return (
    <div className="space-y-3 text-sm" aria-live="polite">
      <p>{t('found', { total: result.total })}</p>
      <Alert variant={result.key_check === 'opens' ? 'default' : 'destructive'}>
        <AlertDescription>{t(`key.${result.key_check}`)}</AlertDescription>
      </Alert>
      {result.truncated ? <p>{t('truncated')}</p> : null}
      <ul className="max-h-56 space-y-2 overflow-y-auto">
        {result.snapshots.map((s) => {
          const hours = Math.floor(s.age_seconds / 3600)
          return (
            <li key={s.key} className="rounded-md border border-border p-2">
              <p className="font-mono text-xs break-all">{s.key}</p>
              <p className="text-muted-foreground">
                {hours < 48
                  ? t('ageHours', { value: hours })
                  : t('ageDays', { value: Math.floor(hours / 24) })}
                {' · '}
                {formatBytes(s.size_bytes)}
                {' · '}
                {t(`schema.${s.schema}`)}
              </p>
            </li>
          )
        })}
      </ul>
      {result.command ? (
        <div className="space-y-1">
          <p>{t('commandIntro')}</p>
          <pre className="overflow-x-auto rounded-md border border-border p-2 font-mono text-xs">
            {result.command}
          </pre>
        </div>
      ) : null}
    </div>
  )
}
