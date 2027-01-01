import { useState, type FormEvent } from 'react'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { BrandIcon } from '../BrandIcon'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { Badge } from '@/components/ui/badge'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { WarningsBanner } from '../WarningsBanner'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  useDeleteSecretProvider,
  usePutSecretProvider,
  useSecretProviders,
  useTestSecretProvider,
  type SecretProvider,
  type SecretProviderType,
} from '../../queries/secretProviders'

// Mirrors the server's name rule so bad names fail before the round trip.
const NAME_RE = /^[a-z][a-z0-9_]{0,39}$/

// Stored credential format the server parses for Infisical machine identities.
const IDENTITY_PREFIX = 'infisical-identity:'

// Same shape the server validates for key vault names.
const VAULT_RE = /^[A-Za-z][A-Za-z0-9-]{1,22}[A-Za-z0-9]$/

const SCHEMES: Record<SecretProviderType, string> = {
  doppler: 'doppler',
  infisical: 'infisical',
  onepassword: 'op',
  aws_secrets_manager: 'awssm',
  aws_parameter_store: 'awsps',
  azure_key_vault: 'azkv',
  gcp_secret_manager: 'gcpsm',
  scaleway_secret_manager: 'scwsm',
  phase: 'phase',
}

const REF_SUFFIX: Record<SecretProviderType, string> = {
  doppler: 'SECRET',
  infisical: 'SECRET',
  onepassword: 'ITEM/FIELD',
  aws_secrets_manager: 'SECRET-ID#key',
  aws_parameter_store: 'PARAMETER',
  azure_key_vault: 'SECRET',
  gcp_secret_manager: 'SECRET',
  scaleway_secret_manager: 'SECRET',
  phase: 'KEY',
}

const SCALEWAY_REGION_RE = /^[a-z]{2}-[a-z]{3}$/

// Same shape the server validates for AWS regions, so a typo fails before the round trip.
const REGION_RE = /^[a-z]{2}(-[a-z]+)+-[0-9]{1,2}$/

const TYPE_OPTIONS: { value: SecretProviderType; label: string }[] = [
  { value: 'doppler', label: 'Doppler' },
  { value: 'infisical', label: 'Infisical' },
  { value: 'onepassword', label: '1Password' },
  { value: 'aws_secrets_manager', label: 'AWS Secrets Manager' },
  { value: 'aws_parameter_store', label: 'AWS Parameter Store' },
  { value: 'azure_key_vault', label: 'Azure Key Vault' },
  { value: 'gcp_secret_manager', label: 'Google Secret Manager' },
  { value: 'scaleway_secret_manager', label: 'Scaleway Secret Manager' },
  { value: 'phase', label: 'Phase' },
]

function ProviderForm({
  initial,
  onDone,
  canEdit,
}: {
  initial: SecretProvider | null
  onDone: () => void
  canEdit: boolean
}) {
  const { t } = useTranslation('settings')
  const tc = useUntypedNamespaceT('cloudStorageForms')
  const put = usePutSecretProvider()
  const [name, setName] = useState(initial?.name ?? '')
  const [type, setType] = useState<SecretProviderType>(
    initial?.type ?? 'doppler',
  )
  const [project, setProject] = useState(initial?.project ?? '')
  const [environment, setEnvironment] = useState(initial?.environment ?? '')
  const [path, setPath] = useState(initial?.path ?? '')
  const [baseUrl, setBaseUrl] = useState(initial?.base_url ?? '')
  const [token, setToken] = useState('')
  const [clientId, setClientId] = useState(initial?.client_id ?? '')
  const [clientSecret, setClientSecret] = useState('')
  // Never prefilled: the server never returns the key pair.
  const [region, setRegion] = useState(initial?.region ?? '')
  const [awsKeyId, setAwsKeyId] = useState('')
  const [awsSecret, setAwsSecret] = useState('')
  const [awsSession, setAwsSession] = useState('')
  const [tenantId, setTenantId] = useState('')
  const [error, setError] = useState<string | null>(null)
  const isAws = type === 'aws_secrets_manager' || type === 'aws_parameter_store'
  const isAzure = type === 'azure_key_vault'
  const isDoppler = type === 'doppler'
  const isOnePassword = type === 'onepassword'
  const isInfisical = type === 'infisical'
  const isGcp = type === 'gcp_secret_manager'
  const isScaleway = type === 'scaleway_secret_manager'
  const isPhase = type === 'phase'
  const hasEnv = isDoppler || isInfisical || isPhase
  const hasPath = hasEnv || isScaleway
  const locked = put.isPending || !canEdit

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!NAME_RE.test(name)) {
      setError(t('secretProviders.errName'))
      return
    }
    if (isAws) {
      submitAws()
      return
    }
    if (isAzure) {
      submitAzure()
      return
    }
    if (isGcp || isScaleway) {
      submitProject()
      return
    }
    if (isOnePassword) {
      if (!baseUrl.trim()) {
        setError(t('secretProviders.errBaseUrl'))
        return
      }
      if (!project.trim()) {
        setError(t('secretProviders.errVault'))
        return
      }
    } else if (!project.trim() || !environment.trim()) {
      setError(t('secretProviders.errScope'))
      return
    }
    const id = clientId.trim()
    const secret = clientSecret.trim()
    // An untouched prefilled ID with no new secret keeps the stored credential.
    const idChanged = id !== (initial?.client_id ?? '')
    const useIdentity = isInfisical && (secret !== '' || idChanged)
    if (useIdentity) {
      if (!id || !secret || /[:\s]/.test(id)) {
        setError(
          initial?.client_id
            ? t('secretProviders.errIdentityReenter')
            : t('secretProviders.errIdentity'),
        )
        return
      }
      if (token.trim()) {
        setError(t('secretProviders.errIdentityOrToken'))
        return
      }
    } else if (!initial?.has_token && !token.trim()) {
      setError(t('secretProviders.errToken'))
      return
    }
    const credential = useIdentity
      ? `${IDENTITY_PREFIX}${id}:${secret}`
      : token.trim() || undefined
    setError(null)
    put.mutate(
      {
        name,
        body: {
          type,
          project: project.trim(),
          environment: isOnePassword
            ? undefined
            : environment.trim() || undefined,
          path: isOnePassword ? undefined : path.trim() || undefined,
          base_url: !isDoppler ? baseUrl.trim() || undefined : undefined,
          token: credential,
        },
      },
      {
        onSuccess: () => {
          setToken('')
          setClientSecret('')
          onDone()
        },
      },
    )
  }

  function submitAws() {
    const keyId = awsKeyId.trim()
    const secret = awsSecret.trim()
    const session = awsSession.trim()
    const entered = keyId !== '' || secret !== '' || session !== ''
    if (!REGION_RE.test(region.trim())) {
      setError(tc('aws.errRegion'))
      return
    }
    if (entered && (!keyId || !secret || /[:\s]/.test(keyId + secret))) {
      setError(tc('aws.errKeys'))
      return
    }
    if (!entered && !initial?.has_token) {
      setError(tc('aws.errKeys'))
      return
    }
    // An empty credential keeps the stored key pair.
    const credential = entered
      ? `${keyId}:${secret}${session ? `:${session}` : ''}`
      : undefined
    setError(null)
    put.mutate(
      {
        name,
        body: {
          type,
          project: '',
          region: region.trim(),
          base_url:
            type === 'aws_secrets_manager'
              ? baseUrl.trim() || undefined
              : undefined,
          token: credential,
        },
      },
      {
        onSuccess: () => {
          setAwsKeyId('')
          setAwsSecret('')
          setAwsSession('')
          onDone()
        },
      },
    )
  }

  function submitProject() {
    const credential = token.trim()
    if (!project.trim()) {
      setError(t('secretProviders.errProjectId'))
      return
    }
    if (isScaleway && !SCALEWAY_REGION_RE.test(region.trim())) {
      setError(t('secretProviders.errScalewayRegion'))
      return
    }
    if (!credential && !initial?.has_token) {
      setError(t('secretProviders.errToken'))
      return
    }
    setError(null)
    put.mutate(
      {
        name,
        body: {
          type,
          project: project.trim(),
          region: isScaleway ? region.trim() : undefined,
          path: isScaleway ? path.trim() || undefined : undefined,
          token: credential || undefined,
        },
      },
      {
        onSuccess: () => {
          setToken('')
          onDone()
        },
      },
    )
  }

  function submitAzure() {
    const tenant = tenantId.trim()
    const id = clientId.trim()
    const secret = clientSecret.trim()
    const entered = tenant !== '' || id !== '' || secret !== ''
    if (!VAULT_RE.test(project.trim())) {
      setError(t('secretProviders.errVaultName'))
      return
    }
    if (entered && (!tenant || !id || !secret || /[:\s]/.test(tenant + id))) {
      setError(t('secretProviders.errAzureCreds'))
      return
    }
    if (!entered && !initial?.has_token) {
      setError(t('secretProviders.errAzureCreds'))
      return
    }
    setError(null)
    put.mutate(
      {
        name,
        body: {
          type,
          project: project.trim(),
          // An empty credential keeps the stored one.
          token: entered ? `${tenant}:${id}:${secret}` : undefined,
        },
      },
      {
        onSuccess: () => {
          setTenantId('')
          setClientId('')
          setClientSecret('')
          onDone()
        },
      },
    )
  }

  const message = error ?? (put.isError ? put.error.message : null)

  return (
    <form
      onSubmit={submit}
      className="space-y-3"
      aria-label={t('secretProviders.formLabel')}
    >
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field>
          <FieldLabel htmlFor="sp-name">{t('secretProviders.name')}</FieldLabel>
          <Input
            id="sp-name"
            aria-invalid={message ? true : undefined}
            aria-describedby={message ? 'sp-error' : undefined}
            value={name}
            disabled={initial !== null || locked}
            autoComplete="off"
            placeholder={t('secretProviders.namePlaceholder')}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="sp-type">{t('secretProviders.type')}</FieldLabel>
          <Select
            value={type}
            disabled={locked}
            onValueChange={(v) => {
              setType(v as SecretProviderType)
            }}
          >
            <SelectTrigger id="sp-type">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TYPE_OPTIONS.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {isAws || isScaleway ? (
          <Field>
            <FieldLabel htmlFor="sp-region">{tc('aws.region')}</FieldLabel>
            <Input
              id="sp-region"
              value={region}
              disabled={locked}
              autoComplete="off"
              placeholder={isScaleway ? 'fr-par' : 'us-east-1'}
              onChange={(e) => {
                setRegion(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {!isAws ? (
          <Field>
            <FieldLabel htmlFor="sp-project">
              {isDoppler
                ? t('secretProviders.projectDoppler')
                : isOnePassword
                  ? t('secretProviders.projectOnePassword')
                  : isAzure
                    ? t('secretProviders.vaultName')
                    : isGcp || isScaleway
                      ? t('secretProviders.projectId')
                      : isPhase
                        ? t('secretProviders.appId')
                        : t('secretProviders.projectInfisical')}
            </FieldLabel>
            <Input
              id="sp-project"
              value={project}
              disabled={locked}
              autoComplete="off"
              onChange={(e) => {
                setProject(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {hasEnv ? (
          <Field>
            <FieldLabel htmlFor="sp-env">
              {isDoppler
                ? t('secretProviders.envDoppler')
                : t('secretProviders.envInfisical')}
            </FieldLabel>
            <Input
              id="sp-env"
              value={environment}
              disabled={locked}
              autoComplete="off"
              onChange={(e) => {
                setEnvironment(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {hasPath ? (
          <Field>
            <FieldLabel htmlFor="sp-path">
              {t('secretProviders.path')}
            </FieldLabel>
            <Input
              id="sp-path"
              value={path}
              disabled={locked}
              autoComplete="off"
              placeholder="/"
              onChange={(e) => {
                setPath(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {!isDoppler &&
        !isAzure &&
        !isGcp &&
        !isScaleway &&
        type !== 'aws_parameter_store' ? (
          <Field>
            <FieldLabel htmlFor="sp-base">
              {isOnePassword
                ? t('secretProviders.baseUrlConnect')
                : isAws
                  ? tc('aws.baseUrl')
                  : t('secretProviders.baseUrl')}
            </FieldLabel>
            <Input
              id="sp-base"
              value={baseUrl}
              disabled={locked}
              autoComplete="off"
              placeholder={
                isOnePassword
                  ? 'https://connect.internal:8080'
                  : isAws
                    ? 'https://vpce.internal'
                    : isPhase
                      ? 'https://phase.internal/service/public'
                      : 'https://infisical.internal'
              }
              onChange={(e) => {
                setBaseUrl(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {isAzure ? (
          <Field>
            <FieldLabel htmlFor="sp-tenant">
              {t('secretProviders.tenantId')}
            </FieldLabel>
            <Input
              id="sp-tenant"
              value={tenantId}
              disabled={locked}
              autoComplete="off"
              onChange={(e) => {
                setTenantId(e.target.value)
              }}
            />
          </Field>
        ) : null}
        {isInfisical || isAzure ? (
          <>
            <Field>
              <FieldLabel htmlFor="sp-client-id">
                {t('secretProviders.clientId')}
              </FieldLabel>
              <Input
                id="sp-client-id"
                value={clientId}
                disabled={locked}
                autoComplete="off"
                onChange={(e) => {
                  setClientId(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="sp-client-secret">
                {t('secretProviders.clientSecret')}
              </FieldLabel>
              <SecretInput
                id="sp-client-secret"
                value={clientSecret}
                disabled={locked}
                onChange={(e) => {
                  setClientSecret(e.target.value)
                }}
              />
            </Field>
          </>
        ) : null}
        {isAws ? (
          <>
            <Field>
              <FieldLabel htmlFor="sp-aws-key-id">
                {tc('aws.accessKeyId')}
              </FieldLabel>
              <SecretInput
                id="sp-aws-key-id"
                value={awsKeyId}
                hasExistingValue={initial?.has_token}
                disabled={locked}
                onChange={(e) => {
                  setAwsKeyId(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="sp-aws-secret">
                {tc('aws.secretAccessKey')}
              </FieldLabel>
              <SecretInput
                id="sp-aws-secret"
                value={awsSecret}
                hasExistingValue={initial?.has_token}
                disabled={locked}
                onChange={(e) => {
                  setAwsSecret(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="sp-aws-session">
                {tc('aws.sessionToken')}
              </FieldLabel>
              <SecretInput
                id="sp-aws-session"
                value={awsSession}
                disabled={locked}
                onChange={(e) => {
                  setAwsSession(e.target.value)
                }}
              />
            </Field>
          </>
        ) : isAzure ? null : (
          <Field className="sm:col-span-2">
            <FieldLabel htmlFor="sp-token">
              {isInfisical
                ? t('secretProviders.tokenOrIdentity')
                : isGcp
                  ? t('secretProviders.gcpKey')
                  : t('secretProviders.token')}
            </FieldLabel>
            <SecretInput
              id="sp-token"
              value={token}
              hasExistingValue={initial?.has_token}
              disabled={locked}
              onChange={(e) => {
                setToken(e.target.value)
              }}
            />
          </Field>
        )}
      </div>
      {isAws ? (
        <p className="text-muted-foreground text-xs">
          {tc('aws.keepHint')}{' '}
          <code>
            {SCHEMES[type]}://{name || 'NAME'}/{REF_SUFFIX[type]}
          </code>
        </p>
      ) : null}
      {isAzure ? (
        <p className="text-muted-foreground text-xs">
          {t('secretProviders.azureHint')}{' '}
          <code>azkv://{name || 'NAME'}/SECRET</code>
        </p>
      ) : null}
      {message ? (
        <p id="sp-error" role="alert" className="text-destructive text-sm">
          {message}
        </p>
      ) : null}
      {!canEdit ? (
        <p className="text-muted-foreground text-xs">
          {t('secretProviders.readOnly')}
        </p>
      ) : null}
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={locked}>
          {put.isPending
            ? t('secretProviders.saving')
            : t('secretProviders.save')}
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onDone}>
          {t('secretProviders.cancel')}
        </Button>
      </div>
    </form>
  )
}

// Origin only, so any userinfo or query in a stored URL is never rendered.
function connectOrigin(raw: string | undefined): string {
  if (!raw) return ''
  try {
    return new URL(raw).origin
  } catch {
    return ''
  }
}

function ProviderRow({
  provider,
  onEdit,
}: {
  provider: SecretProvider
  onEdit: () => void
}) {
  const { t } = useTranslation('settings')
  const test = useTestSecretProvider()
  const del = useDeleteSecretProvider()
  const isAws =
    provider.type === 'aws_secrets_manager' ||
    provider.type === 'aws_parameter_store'
  const isAzure = provider.type === 'azure_key_vault'

  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          {isAws ? <BrandIcon name="aws" className="size-4" /> : null}
          {isAzure ? <BrandIcon name="azure" className="size-4" /> : null}
          <span className="font-medium">{provider.name}</span>
          <Badge variant="muted">{provider.type}</Badge>
          {provider.self_hosted ? (
            <Badge variant="outline">{t('secretProviders.selfHosted')}</Badge>
          ) : null}
          {!provider.has_token ? (
            <Badge variant="destructive">{t('secretProviders.noToken')}</Badge>
          ) : null}
        </div>
        <p className="text-muted-foreground truncate text-xs">
          {isAws
            ? provider.region
            : isAzure || provider.type === 'gcp_secret_manager'
              ? provider.project
              : provider.type === 'scaleway_secret_manager'
                ? `${provider.project} / ${provider.region ?? ''}`
                : provider.type === 'onepassword'
                  ? [connectOrigin(provider.base_url), provider.project]
                      .filter(Boolean)
                      .join(' / ')
                  : `${provider.project} / ${provider.environment}`}
          {provider.path ? ` ${provider.path}` : ''}
          {' · '}
          <code>
            {`${SCHEMES[provider.type]}://${provider.name}/${REF_SUFFIX[provider.type]}`}
          </code>
        </p>
        {test.data ? (
          <p
            role="status"
            className={
              test.data.ok
                ? 'text-xs text-emerald-600'
                : 'text-destructive text-xs'
            }
          >
            {test.data.ok
              ? t('secretProviders.testOk')
              : (test.data.reason ?? t('secretProviders.testFail'))}
          </p>
        ) : null}
        {test.isError ? (
          <p role="alert" className="text-destructive text-xs">
            {test.error.message}
          </p>
        ) : null}
        {/* A test result carries fresh warnings, so it replaces the listed ones. */}
        <WarningsBanner
          className="mt-2"
          title={t('secretBackend.warningsTitle')}
          warnings={test.data ? test.data.warnings : provider.warnings}
        />
      </div>
      <div className="flex gap-1">
        <Button
          size="xs"
          variant="outline"
          disabled={test.isPending}
          onClick={() => {
            test.mutate(provider.name)
          }}
        >
          {test.isPending
            ? t('secretProviders.testing')
            : t('secretProviders.test')}
        </Button>
        <Button size="xs" variant="outline" onClick={onEdit}>
          {t('secretProviders.edit')}
        </Button>
        <ConfirmAction
          trigger={(open) => (
            <Button size="xs" variant="destructive" onClick={open}>
              {t('secretProviders.remove')}
            </Button>
          )}
          title={t('secretProviders.removeTitle', { name: provider.name })}
          consequences={[t('secretProviders.removeConsequence')]}
          confirmLabel={t('secretProviders.remove')}
          pending={del.isPending}
          error={del.isError ? del.error.message : null}
          onConfirm={(close) => {
            del.mutate(provider.name, { onSuccess: close })
          }}
        />
      </div>
    </li>
  )
}

export default function SecretProvidersSection() {
  const { t } = useTranslation('settings')
  const { data, isPending, isError, error } = useSecretProviders()
  const canEdit = useIsRoot()
  const [editing, setEditing] = useState<SecretProvider | 'new' | null>(null)

  return (
    <Card>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-base font-semibold">
              {t('secretProviders.title')}
            </h2>
            <p className="text-muted-foreground text-sm">
              {t('secretProviders.hint')} <code>doppler://NAME/SECRET</code>{' '}
              <code>infisical://NAME/[dir/]SECRET</code>{' '}
              <code>op://NAME/[VAULT/]ITEM/FIELD</code>{' '}
              <code>awssm://NAME/SECRET-ID#key</code>{' '}
              <code>awsps://NAME/PARAMETER</code>{' '}
              <code>azkv://NAME/SECRET</code> <code>gcpsm://NAME/SECRET</code>{' '}
              <code>scwsm://NAME/[dir/]SECRET</code>{' '}
              <code>phase://NAME/[dir/]KEY</code>
            </p>
          </div>
          {editing === null ? (
            <Button
              size="sm"
              variant="outline"
              disabled={!canEdit}
              onClick={() => {
                setEditing('new')
              }}
            >
              {t('secretProviders.add')}
            </Button>
          ) : null}
        </div>
        {!canEdit ? (
          <p className="text-muted-foreground text-xs">
            {t('secretProviders.readOnly')}
          </p>
        ) : null}
        {editing !== null ? (
          <ProviderForm
            key={editing === 'new' ? 'new' : editing.name}
            canEdit={canEdit}
            initial={editing === 'new' ? null : editing}
            onDone={() => {
              setEditing(null)
            }}
          />
        ) : null}
        {isPending ? (
          <p className="text-muted-foreground text-sm">
            {t('secretProviders.loading')}
          </p>
        ) : isError ? (
          <p role="alert" className="text-destructive text-sm">
            {error.message}
          </p>
        ) : data.length === 0 ? (
          <EmptyState
            compact
            icon={<KeyGlassIcon className="size-5" />}
            title={t('secretProviders.empty')}
            action={
              canEdit ? (
                <Button size="sm" onClick={() => setEditing('new')}>
                  {t('secretProviders.add')}
                </Button>
              ) : undefined
            }
          />
        ) : (
          <ul className="divide-border divide-y">
            {data.map((p) => (
              <ProviderRow
                key={p.name}
                provider={p}
                onEdit={() => {
                  setEditing(p)
                }}
              />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}
