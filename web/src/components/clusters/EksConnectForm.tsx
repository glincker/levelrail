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
import { isEksDisabled, useConnectCluster } from '../../queries/clusters'
import { Summary } from '@/components/ui/summary'

// These mirror the server patterns so a typo is caught before the secret is sent.
const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/
const REGION_RE = /^[a-z]{2}(-[a-z]+)+-[0-9]$/
const CLUSTER_RE = /^[0-9A-Za-z][0-9A-Za-z_-]{0,99}$/
const KEY_ID_RE = /^[A-Z0-9]{16,128}$/
const HOST_SUFFIXES = ['.eks.amazonaws.com', '.eks.amazonaws.com.cn']

function suggestName(cluster: string): string {
  return cluster
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

function hostLooksValid(server: string): boolean {
  try {
    const host = new URL(server).hostname.toLowerCase()
    return HOST_SUFFIXES.some((s) => host.endsWith(s))
  } catch {
    return false
  }
}

export function EksConnectForm({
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
  const [region, setRegion] = useState('')
  const [clusterName, setClusterName] = useState('')
  const [server, setServer] = useState('')
  const [ca, setCa] = useState('')
  const [keyId, setKeyId] = useState('')
  const [secret, setSecret] = useState('')
  const [session, setSession] = useState('')
  const [error, setError] = useState<{
    disabled: boolean
    text: string
  } | null>(null)

  const effectiveName = nameTouched ? name : suggestName(clusterName)
  const taken = existing.includes(effectiveName)
  const nameValid = NAME_RE.test(effectiveName) && !taken
  const regionValid = REGION_RE.test(region.trim())
  const clusterValid = CLUSTER_RE.test(clusterName.trim())
  const keyValid = KEY_ID_RE.test(keyId.trim())
  const serverOk = server.trim() === '' || hostLooksValid(server.trim())
  const ready =
    nameValid &&
    regionValid &&
    clusterValid &&
    keyValid &&
    server.trim() !== '' &&
    ca.trim() !== '' &&
    secret.trim() !== ''
  const canSubmit = ready && !connect.isPending

  function clearSecrets() {
    setKeyId('')
    setSecret('')
    setSession('')
  }

  async function readFile(file: File | undefined) {
    const text = await caPick.read(file)
    if (text !== null) setCa(text)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    const sessionToken = session.trim()
    connect.mutate(
      {
        name: effectiveName,
        server: server.trim(),
        ca: ca.trim(),
        auth: 'aws_eks',
        eks: {
          region: region.trim(),
          cluster_name: clusterName.trim(),
          access_key_id: keyId.trim(),
          secret_access_key: secret.trim(),
          ...(sessionToken ? { session_token: sessionToken } : {}),
        },
      },
      {
        onSuccess: () => {
          toast.add({ title: t('connect.done'), type: 'success' })
          onConnected?.(effectiveName)
          setName('')
          setNameTouched(false)
          setRegion('')
          setClusterName('')
          setServer('')
          setCa('')
        },
        onError: (err) => {
          setError({ disabled: isEksDisabled(err), text: err.message })
        },
        // Drop the mutation (and the secrets in its variables) once it settles.
        onSettled: () => {
          connect.reset()
        },
      },
    )
    setError(null)
    clearSecrets()
  }

  const hostRefused = error
    ? /server host must end in/i.test(error.text)
    : false

  return (
    <form
      onSubmit={(e) => {
        submit(e)
      }}
      aria-label={t('eks.title')}
      autoComplete="off"
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-end gap-3">
        <h2 className="mr-auto flex items-center gap-2 text-sm font-semibold">
          {t('eks.title')}
          <BetaBadge />
        </h2>
        {modeSwitch}
      </div>

      <div className="grid gap-3 md:grid-cols-4">
        <Field className="gap-1">
          <Label htmlFor="eks-name">{t('connect.name')}</Label>
          <Input
            id="eks-name"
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
        <div className="flex flex-col gap-1">
          <Label htmlFor="eks-region">{t('eks.region')}</Label>
          <Input
            id="eks-region"
            value={region}
            placeholder={t('eks.regionPlaceholder')}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={region !== '' && !regionValid}
            onChange={(e) => {
              setRegion(e.target.value)
            }}
          />
          {region !== '' && !regionValid ? (
            <p className="text-xs text-destructive">{t('eks.regionInvalid')}</p>
          ) : null}
        </div>
        <div className="flex flex-col gap-1 md:col-span-2">
          <Label htmlFor="eks-cluster">{t('eks.clusterName')}</Label>
          <Input
            id="eks-cluster"
            value={clusterName}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={clusterName !== '' && !clusterValid}
            onChange={(e) => {
              setClusterName(e.target.value)
            }}
          />
          {clusterName !== '' && !clusterValid ? (
            <p className="text-xs text-destructive">
              {t('eks.clusterNameInvalid')}
            </p>
          ) : null}
        </div>
      </div>

      <div className="flex flex-col gap-1">
        <Label htmlFor="eks-server">{t('eks.server')}</Label>
        <Input
          id="eks-server"
          value={server}
          inputMode="url"
          autoComplete="off"
          spellCheck={false}
          placeholder="https://ABCDEF.gr7.eu-west-1.eks.amazonaws.com"
          onChange={(e) => {
            setServer(e.target.value)
          }}
        />
        <p className="text-xs text-muted-foreground">{t('eks.serverHint')}</p>
        {serverOk ? null : (
          <p role="status" className="text-xs text-destructive">
            {t('eks.serverHostWarning')}
          </p>
        )}
      </div>

      <div className="flex flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="eks-ca">{t('eks.ca')}</Label>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              fileRef.current?.click()
            }}
          >
            {t('eks.caFile')}
          </Button>
          <input
            ref={fileRef}
            type="file"
            aria-label={t('eks.caFileLabel')}
            className="sr-only"
            tabIndex={-1}
            onChange={(e) => {
              void readFile(e.target.files?.[0])
              e.target.value = ''
            }}
          />
        </div>
        <Textarea
          id="eks-ca"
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
        <p className="text-xs text-muted-foreground">{t('eks.caHint')}</p>
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        <div className="flex flex-col gap-1">
          <Label htmlFor="eks-key-id">{t('eks.keyId')}</Label>
          <SecretInput
            id="eks-key-id"
            value={keyId}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={keyId !== '' && !keyValid}
            onChange={(e) => {
              setKeyId(e.target.value)
            }}
          />
          {keyId !== '' && !keyValid ? (
            <p className="text-xs text-destructive">{t('eks.keyIdInvalid')}</p>
          ) : null}
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="eks-secret">{t('eks.secret')}</Label>
          <SecretInput
            id="eks-secret"
            value={secret}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setSecret(e.target.value)
            }}
          />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="eks-session">{t('eks.sessionToken')}</Label>
          <SecretInput
            id="eks-session"
            value={session}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setSession(e.target.value)
            }}
          />
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{t('eks.sessionHint')}</p>

      <details className="rounded-md border border-border px-2 py-1 text-xs">
        <Summary className="py-1 font-medium">{t('eks.iamSummary')}</Summary>
        <ul className="flex list-disc flex-col gap-1 py-1 pl-4 text-muted-foreground">
          <li>{t('eks.iamToken')}</li>
          <li>{t('eks.iamMap')}</li>
          <li>{t('eks.iamBind')}</li>
        </ul>
      </details>

      {error ? (
        <div role="alert" className="text-sm text-destructive">
          <p>
            {error.disabled
              ? t('eks.disabled')
              : hostRefused
                ? t('eks.hostRefused')
                : error.text}
          </p>
          {error.disabled ? (
            <EnableClusterSetting setting="k8s.eks_enabled" />
          ) : null}
          {error.disabled ? (
            <p className="text-xs text-muted-foreground">
              {t('eks.disabledHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('eks.disabledLink')}
              </a>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!canSubmit}>
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {connect.isPending ? t('connect.pending') : t('eks.submit')}
        </Button>
      </div>
    </form>
  )
}
