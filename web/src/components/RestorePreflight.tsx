import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useRestorePreflight,
  type RestorePreflightInput,
  type RestorePreflightResult,
} from '../queries/restorePreflight'
import { formatBytes } from '../lib/format'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Checkbox } from './ui/checkbox'
import { CodeBlock } from './ui/code-block'
import { Label } from './ui/label'
import { SecretInput } from './ui/secret-input'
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
  active = true,
}: {
  initialSetupToken: string
  onBack: () => void
  active?: boolean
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
  const heading = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    if (active) heading.current?.focus()
  }, [active])

  return (
    <div className="mt-4 space-y-4">
      <div className="space-y-1">
        <h2 ref={heading} tabIndex={-1} className="text-sm font-medium">
          {t('title')}
        </h2>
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
            <SecretInput
              id="restore-identity"
              spellCheck={false}
              data-1p-ignore
              data-lpignore="true"
              required
              className="font-mono"
              value={form.identity}
              onChange={(e) => setForm({ ...form, identity: e.target.value })}
              onPaste={(e) => {
                // A pasted identity file would collapse into one comment line.
                const text = e.clipboardData.getData('text')
                const key = text
                  .split('\n')
                  .map((l) => l.trim())
                  .find((l) => l.startsWith('AGE-SECRET-KEY-'))
                if (!text.includes('\n') || !key) return
                e.preventDefault()
                setForm({ ...form, identity: key })
              }}
            />
          </Field>
          <div className="flex items-center gap-2">
            <Checkbox
              id="restore-path-style"
              checked={form.path_style}
              onCheckedChange={(v) => setForm({ ...form, path_style: v })}
            />
            <Label htmlFor="restore-path-style">{t('pathStyle')}</Label>
          </div>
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
      <p role="status" className="text-sm empty:sr-only">
        {!check.data
          ? null
          : check.data.total === 0
            ? t('noBackups')
            : t('found', { total: check.data.total })}
      </p>
      {check.data ? <PreflightResult result={check.data} /> : null}
      <Button type="button" variant="link" className="w-full" onClick={onBack}>
        {t('back')}
      </Button>
    </div>
  )
}

function PreflightResult({ result }: { result: RestorePreflightResult }) {
  const { t } = useTranslation('restoreSetup')
  if (result.total === 0) {
    return result.truncated ? <p className="text-sm">{t('truncated')}</p> : null
  }
  return (
    <div className="space-y-3 text-sm">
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
          <CodeBlock code={result.command} label={t('commandLabel')} wrap />
        </div>
      ) : null}
    </div>
  )
}

// ref: b91678c69c0b
