import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { DnsHostTile } from '@/components/dns/DnsHostChip'
import type { DnsValidation } from '@/queries/dnsProviderHelp'
import { ProviderBetaBadge, ProviderGuide } from './ProviderGuide'
import { ValidationBlock } from './ValidationBlock'
import {
  cloudflareDnsSettingsQueryOptions,
  useDisconnectCloudflareDns,
  useUpdateCloudflareDnsSettings,
} from '@/queries/cloudflareDns'
import {
  route53DnsSettingsQueryOptions,
  useDisconnectRoute53Dns,
  useTestRoute53Dns,
  useUpdateRoute53DnsSettings,
} from '@/queries/route53Dns'
import {
  useDisconnectGoogleCloudDns,
  useGoogleCloudDnsSettings,
  useTestGoogleCloudDns,
  useUpdateGoogleCloudDns,
} from '@/queries/googleCloudDns'
import type { DnsZone } from '@/types/dns'
import {
  dnsTokenProviderQueryOptions,
  useDisconnectDnsTokenProvider,
  useTestDnsTokenProvider,
  useUpdateDnsTokenProvider,
} from '@/queries/dnsTokenProviders'
import {
  isTokenProviderId,
  type ProviderId,
  type ProviderState,
  type TokenProviderId,
} from './providers'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Fields joined with ":" into the one credential the backend parses for each provider.
type TokenFieldLabel =
  | 'field.godaddyKey'
  | 'field.godaddySecret'
  | 'field.namecheapUser'
  | 'field.namecheapKey'
  | 'field.namecheapIp'
  | 'field.ovhKey'
  | 'field.ovhSecret'
  | 'field.ovhConsumer'
  | 'field.infomaniakToken'

const TOKEN_FIELDS: Record<
  TokenProviderId,
  { key: string; label: TokenFieldLabel; secret: boolean }[]
> = {
  godaddy: [
    { key: 'key', label: 'field.godaddyKey', secret: false },
    { key: 'secret', label: 'field.godaddySecret', secret: true },
  ],
  namecheap: [
    { key: 'apiUser', label: 'field.namecheapUser', secret: false },
    { key: 'apiKey', label: 'field.namecheapKey', secret: true },
    { key: 'clientIp', label: 'field.namecheapIp', secret: false },
  ],
  ovh: [
    { key: 'appKey', label: 'field.ovhKey', secret: false },
    { key: 'appSecret', label: 'field.ovhSecret', secret: true },
    { key: 'consumerKey', label: 'field.ovhConsumer', secret: true },
  ],
  infomaniak: [{ key: 'token', label: 'field.infomaniakToken', secret: true }],
}

interface Step {
  key: 'credential' | 'zones' | 'permission'
  label?: string
  ok: boolean
  detail?: string
}

function ProviderForm({
  id,
  onSaved,
  busy,
  setBusy,
}: {
  id: ProviderId
  onSaved: (v: DnsValidation | null) => void
  busy: boolean
  setBusy: (b: boolean) => void
}) {
  const { t } = useTranslation('dnsProviders')
  const label = t(`providers.${id}`)
  const cfSettings = useQuery(cloudflareDnsSettingsQueryOptions())
  const r53Settings = useQuery(route53DnsSettingsQueryOptions())
  const gcpSettings = useGoogleCloudDnsSettings()
  const gdSettings = useQuery(dnsTokenProviderQueryOptions('godaddy'))
  const ncSettings = useQuery(dnsTokenProviderQueryOptions('namecheap'))
  const ovSettings = useQuery(dnsTokenProviderQueryOptions('ovh'))
  const ikSettings = useQuery(dnsTokenProviderQueryOptions('infomaniak'))
  const gd = useUpdateDnsTokenProvider('godaddy')
  const nc = useUpdateDnsTokenProvider('namecheap')
  const ov = useUpdateDnsTokenProvider('ovh')
  const ik = useUpdateDnsTokenProvider('infomaniak')
  const gdCheck = useTestDnsTokenProvider('godaddy')
  const ncCheck = useTestDnsTokenProvider('namecheap')
  const ovCheck = useTestDnsTokenProvider('ovh')
  const ikCheck = useTestDnsTokenProvider('infomaniak')
  const cf = useUpdateCloudflareDnsSettings()
  const r53 = useUpdateRoute53DnsSettings()
  const gcp = useUpdateGoogleCloudDns()
  const [token, setToken] = useState('')
  const [keyId, setKeyId] = useState('')
  const [secret, setSecret] = useState('')
  const [region, setRegion] = useState('')
  const [zoneId, setZoneId] = useState('')
  const [json, setJson] = useState('')
  const [parts, setParts] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)

  const stored =
    id === 'cloudflare'
      ? !!cfSettings.data?.has_token
      : id === 'route53'
        ? !!r53Settings.data?.has_access_key_id
        : id === 'godaddy'
          ? !!gdSettings.data?.has_key
          : id === 'namecheap'
            ? !!ncSettings.data?.has_key
            : id === 'ovh'
              ? !!ovSettings.data?.has_key
              : id === 'infomaniak'
                ? !!ikSettings.data?.has_key
                : !!gcpSettings.data?.has_key

  const afterSave = (res?: {
    verification?: { validation?: DnsValidation }
  }) => {
    // Secrets leave component state the moment the server has them.
    setToken('')
    setKeyId('')
    setSecret('')
    setJson('')
    setParts({})
    setError(null)
    toast.add({ title: t('sheet.saved', { provider: label }), type: 'success' })
    onSaved(res?.verification?.validation ?? null)
  }
  const checkUnsaved = (pid: TokenProviderId, credential: string) => {
    setBusy(true)
    ;({
      godaddy: gdCheck,
      namecheap: ncCheck,
      ovh: ovCheck,
      infomaniak: ikCheck,
    })[pid].mutate(
      { credential },
      {
        onSuccess: (r) => onSaved(r.validation ?? null),
        onError: fail,
        onSettled: () => setBusy(false),
      },
    )
  }
  const fail = (e: Error) =>
    setError(t('sheet.saveFailed', { error: e.message }))

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    const done = {
      onSuccess: afterSave,
      onError: fail,
      onSettled: () => setBusy(false),
    }
    if (id === 'cloudflare') {
      cf.mutate({ enabled: true, token: token.trim() || undefined }, done)
    } else if (id === 'route53') {
      r53.mutate(
        {
          enabled: true,
          region: region.trim() || r53Settings.data?.region,
          hosted_zone_id: zoneId.trim() || r53Settings.data?.hosted_zone_id,
          access_key_id: keyId.trim() || undefined,
          secret_access_key: secret.trim() || undefined,
        },
        done,
      )
    } else if (isTokenProviderId(id)) {
      const credential = tokenCredential(id)
      ;({
        godaddy: gd,
        namecheap: nc,
        ovh: ov,
        infomaniak: ik,
      })[id].mutate(
        { enabled: true, credential: credential || undefined },
        done,
      )
    } else {
      gcp.mutate(
        { enabled: true, service_account_json: json.trim() || undefined },
        done,
      )
    }
  }

  const tokenCredential = (pid: TokenProviderId) =>
    TOKEN_FIELDS[pid].every((f) => parts[f.key]?.trim())
      ? TOKEN_FIELDS[pid].map((f) => (parts[f.key] ?? '').trim()).join(':')
      : ''
  const tokenFilled = isTokenProviderId(id)
    ? TOKEN_FIELDS[id].filter((f) => parts[f.key]?.trim()).length
    : 0
  const empty =
    id === 'cloudflare'
      ? !token.trim()
      : id === 'route53'
        ? !keyId.trim() && !secret.trim()
        : isTokenProviderId(id)
          ? tokenFilled === 0
          : !json.trim()
  // A token provider needs every part together, never half a credential.
  const partial = isTokenProviderId(id) && !tokenCredential(id) && !empty
  const needsSecret = (!stored && empty) || partial

  return (
    <form onSubmit={submit} className="space-y-3" aria-label={label}>
      {id === 'cloudflare' ? (
        <Field>
          <FieldLabel htmlFor="dnsp-cf-token">
            {t('field.cloudflareToken')}
          </FieldLabel>
          <Input
            id="dnsp-cf-token"
            type="password"
            autoComplete="off"
            spellCheck={false}
            value={token}
            onChange={(e) => setToken(e.target.value)}
            disabled={busy}
          />
        </Field>
      ) : null}
      {id === 'route53' ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="dnsp-r53-key">
                {t('field.accessKeyId')}
              </FieldLabel>
              <Input
                id="dnsp-r53-key"
                autoComplete="off"
                spellCheck={false}
                value={keyId}
                onChange={(e) => setKeyId(e.target.value)}
                disabled={busy}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="dnsp-r53-secret">
                {t('field.secretAccessKey')}
              </FieldLabel>
              <Input
                id="dnsp-r53-secret"
                type="password"
                autoComplete="off"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                disabled={busy}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="dnsp-r53-region">
                {t('field.region')}
              </FieldLabel>
              <Input
                id="dnsp-r53-region"
                autoComplete="off"
                placeholder={r53Settings.data?.region ?? 'us-east-1'}
                value={region}
                onChange={(e) => setRegion(e.target.value)}
                disabled={busy}
              />
              <FieldDescription>
                {t('field.regionHint', {
                  region: r53Settings.data?.region ?? 'us-east-1',
                })}
              </FieldDescription>
            </Field>
            <Field>
              <FieldLabel htmlFor="dnsp-r53-zone">
                {t('field.hostedZoneId')}
              </FieldLabel>
              <Input
                id="dnsp-r53-zone"
                autoComplete="off"
                placeholder={r53Settings.data?.hosted_zone_id ?? ''}
                value={zoneId}
                onChange={(e) => setZoneId(e.target.value)}
                disabled={busy}
              />
              <FieldDescription>{t('field.hostedZoneHint')}</FieldDescription>
            </Field>
          </div>
        </>
      ) : null}
      {isTokenProviderId(id) ? (
        <div className="grid gap-3 sm:grid-cols-2">
          {TOKEN_FIELDS[id].map((f) => (
            <Field key={f.key}>
              <FieldLabel htmlFor={`dnsp-${id}-${f.key}`}>
                {t(f.label)}
              </FieldLabel>
              <Input
                id={`dnsp-${id}-${f.key}`}
                type={f.secret ? 'password' : 'text'}
                autoComplete="off"
                spellCheck={false}
                value={parts[f.key] ?? ''}
                onChange={(e) =>
                  setParts((prev) => ({ ...prev, [f.key]: e.target.value }))
                }
                disabled={busy}
              />
            </Field>
          ))}
        </div>
      ) : null}
      {id === 'googleclouddns' ? (
        <Field>
          <FieldLabel htmlFor="dnsp-gcp-json">
            {t('field.serviceAccount')}
          </FieldLabel>
          <Input
            id="dnsp-gcp-json"
            type="password"
            autoComplete="off"
            spellCheck={false}
            value={json}
            onChange={(e) => setJson(e.target.value)}
            disabled={busy}
          />
        </Field>
      ) : null}
      {stored ? (
        <FieldDescription>{t('sheet.keepHint')}</FieldDescription>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {error}
        </p>
      ) : null}
      {isTokenProviderId(id) && tokenCredential(id) ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={busy}
          onClick={() => checkUnsaved(id, tokenCredential(id))}
        >
          {t('test.button')}
        </Button>
      ) : null}
      <Button type="submit" size="sm" disabled={busy || needsSecret}>
        {busy
          ? t('sheet.saving')
          : stored
            ? t('sheet.update')
            : t('sheet.save')}
      </Button>
    </form>
  )
}

function TestPanel({
  id,
  state,
  zones,
  refetchZones,
  onResult,
}: {
  id: ProviderId
  state: ProviderState
  zones: DnsZone[]
  refetchZones: () => Promise<DnsZone[] | undefined>
  onResult: (error: string | null) => void
}) {
  const { t } = useTranslation('dnsProviders')
  const gcpTest = useTestGoogleCloudDns()
  const r53Test = useTestRoute53Dns()
  const gdTest = useTestDnsTokenProvider('godaddy')
  const ncTest = useTestDnsTokenProvider('namecheap')
  const ovTest = useTestDnsTokenProvider('ovh')
  const ikTest = useTestDnsTokenProvider('infomaniak')
  const { copy, copied } = useCopyToClipboard()
  const [policy, setPolicy] = useState('')
  const [steps, setSteps] = useState<Step[] | null>(null)
  const [running, setRunning] = useState(false)
  const [validation, setValidation] = useState<DnsValidation | null>(null)

  const run = async () => {
    setRunning(true)
    try {
      if (id === 'googleclouddns') {
        const r = await gcpTest.mutateAsync()
        setSteps([
          { key: 'credential', ok: r.ok, detail: r.ok ? undefined : r.error },
          {
            key: 'zones',
            ok: r.ok,
            detail: r.ok
              ? t('test.zonesCount', { count: r.zones?.length ?? 0 })
              : undefined,
          },
        ])
        onResult(r.ok ? null : (r.error ?? t('test.failed')))
      } else if (isTokenProviderId(id)) {
        const zone = zones.find((z) => z.provider === id)?.name
        const r = await {
          godaddy: gdTest,
          namecheap: ncTest,
          ovh: ovTest,
          infomaniak: ikTest,
        }[id].mutateAsync(zone ? { zone } : undefined)
        setValidation(r.validation ?? null)
        setSteps([
          { key: 'credential', ok: r.ok, detail: r.ok ? undefined : r.error },
          {
            key: 'zones',
            ok: r.ok,
            detail: r.ok
              ? t('test.zonesCount', { count: r.zones?.length ?? 0 })
              : undefined,
          },
        ])
        onResult(r.ok ? null : (r.error ?? t('test.failed')))
      } else if (id === 'route53') {
        const r = await r53Test.mutateAsync()
        const perms = r.permissions ?? []
        setPolicy(r.iam_policy ?? '')
        setSteps([
          { key: 'credential', ok: perms.length > 0 || r.ok === true },
          ...perms.map((p) => ({
            key: 'permission' as const,
            label: p.action,
            ok: p.state === 'allowed',
            detail: t(`test.state.${p.state}`),
          })),
        ])
        onResult(r.ok ? null : (r.message ?? t('test.failed')))
      } else {
        const fresh = await refetchZones()
        const count = (fresh ?? zones).filter((z) => z.provider === id).length
        const ok = state.status !== 'notConnected'
        setSteps([
          { key: 'credential', ok },
          {
            key: 'zones',
            ok: ok && count > 0,
            detail: t('test.zonesCount', { count }),
          },
        ])
        onResult(ok && count > 0 ? null : t('test.failed'))
      }
    } catch (e) {
      const message = e instanceof Error ? e.message : t('test.failed')
      setSteps([{ key: 'credential', ok: false, detail: message }])
      onResult(message)
    } finally {
      setRunning(false)
    }
  }

  return (
    <div className="space-y-2">
      <Button
        size="sm"
        variant="outline"
        disabled={running}
        onClick={() => void run()}
      >
        {running ? t('test.running') : t('test.button')}
      </Button>
      {steps ? (
        <ul aria-label={t('test.heading')} className="space-y-1 text-sm">
          {steps.map((s) => (
            <li key={s.key} className="flex items-center gap-2">
              {s.ok ? (
                <CircleCheckGlassIcon
                  className="size-4 text-tone-success"
                  aria-hidden="true"
                />
              ) : (
                <CircleXGlassIcon
                  className="size-4 text-tone-danger"
                  aria-hidden="true"
                />
              )}
              <span>{s.label ?? t(`test.${s.key}`)}</span>
              <span className="text-muted-foreground">
                {s.detail ?? (s.ok ? t('test.ok') : t('test.failed'))}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {validation ? <ValidationBlock v={validation} /> : null}
      {steps && policy ? (
        <div className="space-y-1.5">
          <p className="text-xs text-muted-foreground">
            {t('test.policyHint')}
          </p>
          <pre className="max-h-48 overflow-auto rounded-md bg-muted p-2 text-xs">
            {policy}
          </pre>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              copy(policy)
            }}
          >
            {copied ? t('test.copied') : t('test.copyPolicy')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

export function ProviderSheet({
  id,
  state,
  zones,
  refetchZones,
  onOpenZone,
  onClose,
  onTestResult,
}: {
  id: ProviderId | null
  state: ProviderState | null
  zones: DnsZone[]
  refetchZones: () => Promise<DnsZone[] | undefined>
  onOpenZone: (zone: DnsZone) => void
  onClose: () => void
  onTestResult: (id: ProviderId, error: string | null) => void
}) {
  const { t } = useTranslation('dnsProviders')
  const [busy, setBusy] = useState(false)
  // Keyed by provider so a result never shows on another provider's sheet.
  const [saved, setSaved] = useState<{
    id: ProviderId
    v: DnsValidation
  } | null>(null)
  const [confirm, setConfirm] = useState(false)
  const [zoneQuery, setZoneQuery] = useState('')
  const disconnectCf = useDisconnectCloudflareDns()
  const disconnectR53 = useDisconnectRoute53Dns()
  const disconnectGcp = useDisconnectGoogleCloudDns()
  const disconnectGd = useDisconnectDnsTokenProvider('godaddy')
  const disconnectNc = useDisconnectDnsTokenProvider('namecheap')
  const disconnectOv = useDisconnectDnsTokenProvider('ovh')
  const disconnectIk = useDisconnectDnsTokenProvider('infomaniak')
  const label = id ? t(`providers.${id}`) : ''
  const mine = zones.filter(
    (z) =>
      z.provider === id &&
      z.name.toLowerCase().includes(zoneQuery.trim().toLowerCase()),
  )
  const connected =
    state?.status === 'connected' || state?.status === 'attention'
  const dependents = zones.filter((z) => z.provider === id).map((z) => z.name)
  const mutation =
    id === 'cloudflare'
      ? disconnectCf
      : id === 'route53'
        ? disconnectR53
        : id === 'godaddy'
          ? disconnectGd
          : id === 'namecheap'
            ? disconnectNc
            : id === 'ovh'
              ? disconnectOv
              : id === 'infomaniak'
                ? disconnectIk
                : disconnectGcp

  return (
    <>
      <Sheet open={id !== null} onOpenChange={(o) => !o && onClose()}>
        <SheetContent className="overflow-y-auto p-4 sm:max-w-lg">
          {id && state ? (
            <>
              <SheetHeader className="p-0">
                <SheetTitle className="flex items-center gap-2">
                  <DnsHostTile
                    provider={id === 'googleclouddns' ? 'googlecloud' : id}
                  />
                  {label}
                  <ProviderBetaBadge id={id} />
                </SheetTitle>
                <SheetDescription>{t(`perm.${id}`)}</SheetDescription>
              </SheetHeader>
              {state.status === 'attention' ? (
                <p role="alert" className="text-sm text-tone-danger">
                  {state.error
                    ? t('attention.testFailed', { error: state.error })
                    : t('attention.noCredential')}
                </p>
              ) : null}
              <ProviderGuide id={id} />
              <ProviderForm
                id={id}
                onSaved={(v) => setSaved(v ? { id, v } : null)}
                busy={busy}
                setBusy={setBusy}
              />
              {saved && saved.id === id ? (
                <ValidationBlock v={saved.v} />
              ) : null}
              {connected ? (
                <>
                  <TestPanel
                    id={id}
                    state={state}
                    zones={zones}
                    refetchZones={refetchZones}
                    onResult={(e) => onTestResult(id, e)}
                  />
                  <section className="space-y-2">
                    <h3 className="text-sm font-medium">
                      {t('zones.inProvider')}
                    </h3>
                    <div className="relative">
                      <SearchGlassIcon
                        className="pointer-events-none absolute top-2.5 left-2.5 size-4 text-muted-foreground"
                        aria-hidden="true"
                      />
                      <Input
                        aria-label={t('zones.searchInSheet')}
                        placeholder={t('zones.searchInSheet')}
                        className="pl-8"
                        value={zoneQuery}
                        onChange={(e) => setZoneQuery(e.target.value)}
                      />
                    </div>
                    <ul className="divide-y divide-border rounded-md border border-border">
                      {mine.map((z) => (
                        <li key={z.id}>
                          <button
                            type="button"
                            className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
                            onClick={() => onOpenZone(z)}
                          >
                            <span className="truncate font-mono">
                              <ClipReveal text={z.name} />
                              {z.name}
                            </span>
                            <Badge variant="muted">{z.record_count ?? 0}</Badge>
                          </button>
                        </li>
                      ))}
                      {mine.length === 0 ? (
                        <li className="px-3 py-2 text-sm text-muted-foreground">
                          {t('zones.none')}
                        </li>
                      ) : null}
                    </ul>
                  </section>
                  <Button
                    size="sm"
                    variant="outline"
                    className="self-start text-tone-danger"
                    onClick={() => {
                      mutation.reset()
                      setConfirm(true)
                    }}
                  >
                    {t('sheet.disconnect')}
                  </Button>
                </>
              ) : null}
            </>
          ) : null}
        </SheetContent>
      </Sheet>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        tone="destructive"
        title={t('sheet.disconnectTitle', { provider: label })}
        description={
          dependents.length > 0
            ? `${t('sheet.disconnectBody')} ${t('sheet.disconnectZones', { zones: dependents.join(', ') })}`
            : t('sheet.disconnectBody')
        }
        confirmLabel={t('sheet.disconnectConfirm')}
        pendingLabel={t('sheet.disconnecting')}
        requireTyped={label}
        pending={mutation.isPending}
        error={mutation.isError ? mutation.error.message : null}
        onConfirm={() =>
          mutation.mutate(undefined, {
            onSuccess: () => {
              setConfirm(false)
              toast.add({
                title: t('sheet.disconnected', { provider: label }),
                type: 'success',
              })
            },
          })
        }
      />
    </>
  )
}
