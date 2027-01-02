import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Field, FieldError } from '@/components/ui/field'
import { SecretInput } from '@/components/ui/secret-input'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { BetaBadge } from './BetaBadge'
import { EnableClusterSetting } from './EnableClusterSetting'
import { isAksDisabled, useConnectCluster } from '../../queries/clusters'
import { Summary } from '@/components/ui/summary'

// These mirror the server patterns so a typo is caught before the secret is sent.
const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/
const GUID_RE =
  /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/
const DOMAIN_RE =
  /^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$/
const HOST_SUFFIXES = ['.azmk8s.io', '.azmk8s.us', '.chinacloudapi.cn']

// Uses the first label of the API host, which AKS derives from the cluster DNS prefix.
function suggestName(server: string): string {
  try {
    const label = new URL(server).hostname.split('.')[0] ?? ''
    return label
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 63)
  } catch {
    return ''
  }
}

function hostLooksValid(server: string): boolean {
  try {
    const host = new URL(server).hostname.toLowerCase()
    return HOST_SUFFIXES.some((s) => host.endsWith(s))
  } catch {
    return false
  }
}

function tenantLooksValid(tenant: string): boolean {
  return (
    GUID_RE.test(tenant) || (tenant.length <= 253 && DOMAIN_RE.test(tenant))
  )
}

export function AksConnectForm({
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
  const fileRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
  const [nameTouched, setNameTouched] = useState(false)
  const [server, setServer] = useState('')
  const [ca, setCa] = useState('')
  const [tenantId, setTenantId] = useState('')
  const [clientId, setClientId] = useState('')
  const [secret, setSecret] = useState('')
  const [error, setError] = useState<{
    disabled: boolean
    text: string
  } | null>(null)

  const effectiveName = nameTouched ? name : suggestName(server.trim())
  const taken = existing.includes(effectiveName)
  const nameValid = NAME_RE.test(effectiveName) && !taken
  const tenantValid = tenantLooksValid(tenantId.trim())
  const clientValid = GUID_RE.test(clientId.trim())
  const serverOk = server.trim() === '' || hostLooksValid(server.trim())
  const ready =
    nameValid &&
    tenantValid &&
    clientValid &&
    server.trim() !== '' &&
    ca.trim() !== '' &&
    secret.trim() !== ''
  const canSubmit = ready && !connect.isPending

  async function readFile(file: File | undefined) {
    const text = await caPick.read(file)
    if (text !== null) setCa(text)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    connect.mutate(
      {
        name: effectiveName,
        server: server.trim(),
        ca: ca.trim(),
        auth: 'azure_aks',
        aks: {
          tenant_id: tenantId.trim(),
          client_id: clientId.trim(),
          client_secret: secret.trim(),
        },
      },
      {
        onSuccess: () => {
          toast.add({ title: t('connect.done'), type: 'success' })
          onConnected?.(effectiveName)
          setName('')
          setNameTouched(false)
          setServer('')
          setCa('')
          setTenantId('')
          setClientId('')
        },
        onError: (err) => {
          setError({ disabled: isAksDisabled(err), text: err.message })
        },
        // Drop the mutation (and the secret in its variables) once it settles.
        onSettled: () => {
          connect.reset()
        },
      },
    )
    setError(null)
    setSecret('')
  }

  const hostRefused = error
    ? /server host must end in/i.test(error.text)
    : false

  return (
    <form
      onSubmit={(e) => {
        submit(e)
      }}
      aria-label={t('aks.title')}
      autoComplete="off"
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-end gap-3">
        <h2 className="mr-auto flex items-center gap-2 text-sm font-semibold">
          {t('aks.title')}
          <BetaBadge />
        </h2>
        {modeSwitch}
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        <Field className="gap-1">
          <Label htmlFor="aks-name">{t('connect.name')}</Label>
          <Input
            id="aks-name"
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
          <Label htmlFor="aks-server">{t('aks.server')}</Label>
          <Input
            id="aks-server"
            value={server}
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            placeholder="https://prod-dns-1a2b3c.hcp.westeurope.azmk8s.io:443"
            onChange={(e) => {
              setServer(e.target.value)
            }}
          />
          {serverOk ? (
            <p className="text-xs text-muted-foreground">
              {t('aks.serverHint')}
            </p>
          ) : (
            <p role="status" className="text-xs text-destructive">
              {t('aks.serverHostWarning')}
            </p>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="aks-ca">{t('aks.ca')}</Label>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              fileRef.current?.click()
            }}
          >
            {t('aks.caFile')}
          </Button>
          <input
            ref={fileRef}
            type="file"
            aria-label={t('aks.caFileLabel')}
            className="sr-only"
            tabIndex={-1}
            onChange={(e) => {
              void readFile(e.target.files?.[0])
              e.target.value = ''
            }}
          />
        </div>
        <Textarea
          id="aks-ca"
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
        <p className="text-xs text-muted-foreground">{t('aks.caHint')}</p>
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        <div className="flex flex-col gap-1">
          <Label htmlFor="aks-tenant">{t('aks.tenantId')}</Label>
          <Input
            id="aks-tenant"
            value={tenantId}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={tenantId !== '' && !tenantValid}
            onChange={(e) => {
              setTenantId(e.target.value)
            }}
          />
          {tenantId !== '' && !tenantValid ? (
            <p className="text-xs text-destructive">
              {t('aks.tenantIdInvalid')}
            </p>
          ) : null}
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="aks-client">{t('aks.clientId')}</Label>
          <Input
            id="aks-client"
            value={clientId}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={clientId !== '' && !clientValid}
            onChange={(e) => {
              setClientId(e.target.value)
            }}
          />
          {clientId !== '' && !clientValid ? (
            <p className="text-xs text-destructive">
              {t('aks.clientIdInvalid')}
            </p>
          ) : null}
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="aks-secret">{t('aks.clientSecret')}</Label>
          <SecretInput
            id="aks-secret"
            value={secret}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setSecret(e.target.value)
            }}
          />
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{t('aks.secretHint')}</p>

      <details className="rounded-md border border-border px-2 py-1 text-xs">
        <Summary className="py-1 font-medium">{t('aks.iamSummary')}</Summary>
        <ul className="flex list-disc flex-col gap-1 py-1 pl-4 text-muted-foreground">
          <li>{t('aks.iamEntra')}</li>
          <li>{t('aks.iamPrincipal')}</li>
          <li>{t('aks.iamRole')}</li>
          <li>{t('aks.iamBind')}</li>
        </ul>
      </details>

      {error ? (
        <div role="alert" className="text-sm text-destructive">
          <p>
            {error.disabled
              ? t('aks.disabled')
              : hostRefused
                ? t('aks.hostRefused')
                : error.text}
          </p>
          {error.disabled ? (
            <EnableClusterSetting setting="k8s.aks_enabled" />
          ) : null}
          {error.disabled ? (
            <p className="text-xs text-muted-foreground">
              {t('aks.disabledHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('aks.disabledLink')}
              </a>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!canSubmit}>
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {connect.isPending ? t('connect.pending') : t('aks.submit')}
        </Button>
      </div>
    </form>
  )
}
