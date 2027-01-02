import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Field, FieldError } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { BetaBadge } from './BetaBadge'
import { EnableClusterSetting } from './EnableClusterSetting'
import { isGkeDisabled, useConnectCluster } from '../../queries/clusters'
import { Summary } from '@/components/ui/summary'

// Mirrors the server name pattern so a typo is caught before the key is sent.
const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/
const IPV4_RE = /^\d{1,3}(\.\d{1,3}){3}$/

function suggestName(email: string): string {
  const project = /@([^.]+)\.iam\.gserviceaccount\.com$/.exec(email)?.[1] ?? ''
  return project
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

function hostLooksValid(server: string): boolean {
  try {
    const host = new URL(server).hostname.toLowerCase()
    return (
      host.endsWith('.gke.goog') || IPV4_RE.test(host) || host.startsWith('[')
    )
  } catch {
    return false
  }
}

// Reads only the public parts of the key. The private key is never kept apart.
function keyEmail(text: string): string | null {
  try {
    const parsed: unknown = JSON.parse(text)
    if (typeof parsed !== 'object' || parsed === null) return null
    const rec = parsed as Record<string, unknown>
    const email = rec.client_email
    const priv = rec.private_key
    if (
      rec.type === 'service_account' &&
      typeof email === 'string' &&
      email !== '' &&
      typeof priv === 'string' &&
      priv !== ''
    ) {
      return email
    }
    return null
  } catch {
    return null
  }
}

export function GkeConnectForm({
  existing,
  modeSwitch,
  onConnected,
}: Readonly<{
  existing: readonly string[]
  modeSwitch: ReactNode
  onConnected?: (name: string) => void
}>) {
  const { t } = useTranslation('clusters')
  const connect = useConnectCluster()
  const caPick = useTextFilePick()
  const keyPick = useTextFilePick()
  const caFileRef = useRef<HTMLInputElement>(null)
  const keyFileRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
  const [nameTouched, setNameTouched] = useState(false)
  const [server, setServer] = useState('')
  const [ca, setCa] = useState('')
  const [key, setKey] = useState('')
  const [error, setError] = useState<{
    disabled: boolean
    text: string
  } | null>(null)

  const email = key.trim() === '' ? null : keyEmail(key)
  const keyBad = key.trim() !== '' && email === null
  const effectiveName = nameTouched ? name : suggestName(email ?? '')
  const taken = existing.includes(effectiveName)
  const nameValid = NAME_RE.test(effectiveName) && !taken
  const serverOk = server.trim() === '' || hostLooksValid(server.trim())
  const canSubmit =
    nameValid &&
    server.trim() !== '' &&
    ca.trim() !== '' &&
    email !== null &&
    !connect.isPending

  async function readCa(file: File | undefined) {
    const text = await caPick.read(file)
    if (text !== null) setCa(text)
  }

  async function readKey(file: File | undefined) {
    const text = await keyPick.read(file)
    if (text !== null) setKey(text)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    connect.mutate(
      {
        name: effectiveName,
        server: server.trim(),
        ca: ca.trim(),
        auth: 'gcp_gke',
        gke: { service_account_key: key.trim() },
      },
      {
        onSuccess: () => {
          toast.add({ title: t('connect.done'), type: 'success' })
          onConnected?.(effectiveName)
          setName('')
          setNameTouched(false)
          setServer('')
          setCa('')
        },
        onError: (err) => {
          setError({ disabled: isGkeDisabled(err), text: err.message })
        },
        // Drop the mutation (and the key in its variables) once it settles.
        onSettled: () => {
          connect.reset()
        },
      },
    )
    setError(null)
    setKey('')
  }

  const hostRefused = error
    ? /server host must (be|end in)/i.test(error.text)
    : false

  return (
    <form
      onSubmit={(e) => {
        submit(e)
      }}
      aria-label={t('gke.title')}
      autoComplete="off"
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-end gap-3">
        <h2 className="mr-auto flex items-center gap-2 text-sm font-semibold">
          {t('gke.title')}
          <BetaBadge />
        </h2>
        {modeSwitch}
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        <Field className="gap-1">
          <Label htmlFor="gke-name">{t('connect.name')}</Label>
          <Input
            id="gke-name"
            value={effectiveName}
            autoComplete="off"
            aria-invalid={effectiveName !== '' && !nameValid}
            onChange={(e) => {
              setName(e.target.value)
              setNameTouched(true)
            }}
          />
          {taken ? (
            <FieldError className="text-xs">
              {t('connect.nameTaken')}
            </FieldError>
          ) : null}
        </Field>
        <div className="flex flex-col gap-1 md:col-span-2">
          <Label htmlFor="gke-server">{t('gke.server')}</Label>
          <Input
            id="gke-server"
            value={server}
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            placeholder="https://34.120.0.10"
            onChange={(e) => {
              setServer(e.target.value)
            }}
          />
          {serverOk ? (
            <p className="text-xs text-muted-foreground">
              {t('gke.serverHint')}
            </p>
          ) : (
            <p role="status" className="text-xs text-destructive">
              {t('gke.serverHostWarning')}
            </p>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="gke-ca">{t('gke.ca')}</Label>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              caFileRef.current?.click()
            }}
          >
            {t('gke.caFile')}
          </Button>
          <input
            ref={caFileRef}
            type="file"
            aria-label={t('gke.caFileLabel')}
            className="sr-only"
            tabIndex={-1}
            onChange={(e) => {
              void readCa(e.target.files?.[0])
              e.target.value = ''
            }}
          />
        </div>
        <Textarea
          id="gke-ca"
          value={ca}
          rows={2}
          spellCheck={false}
          autoComplete="off"
          className="min-h-10 font-mono text-xs"
          placeholder={t('connect.caPlaceholder')}
          onChange={(e) => {
            setCa(e.target.value)
          }}
        />
        {caPick.error ? (
          <p role="alert" className="text-xs text-destructive">
            {caPick.error}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">{t('gke.caHint')}</p>
      </div>

      <div className="flex flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="gke-key">{t('gke.key')}</Label>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              keyFileRef.current?.click()
            }}
          >
            {t('gke.keyFile')}
          </Button>
          <input
            ref={keyFileRef}
            type="file"
            accept="application/json,.json"
            aria-label={t('gke.keyFileLabel')}
            className="sr-only"
            tabIndex={-1}
            onChange={(e) => {
              void readKey(e.target.files?.[0])
              e.target.value = ''
            }}
          />
        </div>
        <Textarea
          id="gke-key"
          value={key}
          rows={2}
          spellCheck={false}
          autoComplete="off"
          aria-invalid={keyBad}
          className="min-h-10 font-mono text-xs [-webkit-text-security:disc]"
          onChange={(e) => {
            setKey(e.target.value)
          }}
        />
        {keyPick.error ? (
          <p role="alert" className="text-xs text-destructive">
            {keyPick.error}
          </p>
        ) : null}
        {keyBad ? (
          <p role="status" className="text-xs text-destructive">
            {t('gke.keyInvalid')}
          </p>
        ) : email ? (
          <p role="status" className="text-xs text-muted-foreground">
            {t('gke.keyLoaded', { email })}
          </p>
        ) : (
          <p className="text-xs text-muted-foreground">{t('gke.keyHint')}</p>
        )}
      </div>

      <details className="rounded-md border border-border px-2 py-1 text-xs">
        <Summary className="py-1 font-medium">{t('gke.iamSummary')}</Summary>
        <ul className="flex list-disc flex-col gap-1 py-1 pl-4 text-muted-foreground">
          <li>{t('gke.iamRole')}</li>
          <li>{t('gke.iamBind')}</li>
        </ul>
      </details>

      {error ? (
        <div role="alert" className="text-sm text-destructive">
          <p>
            {error.disabled
              ? t('gke.disabled')
              : hostRefused
                ? t('gke.hostRefused')
                : error.text}
          </p>
          {error.disabled ? (
            <EnableClusterSetting setting="k8s.gke_enabled" />
          ) : null}
          {error.disabled ? (
            <p className="text-xs text-muted-foreground">
              {t('gke.disabledHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('gke.disabledLink')}
              </a>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!canSubmit}>
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {connect.isPending ? t('connect.pending') : t('gke.submit')}
        </Button>
      </div>
    </form>
  )
}
