import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import {
  HSTS_AGES,
  MIN_TLS,
  SSL_MODES,
  isSecurityNoAccess,
  isSecurityUnavailable,
  previewSecurity,
  useZoneSecurity,
  type SecurityPlan,
  type ZoneSecurity,
} from '../../../queries/cloudflareSecurity'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { chipClass } from '../r2/r2Model'
import { SecurityReviewSheet } from '../security/SecurityReviewSheet'
import {
  buildPatch,
  effective,
  isPatchEmpty,
  securityErrorMessage,
  type SecurityDraft,
} from '../security/securityModel'
import type { CloudflareTabProps } from '../tabRegistry'

const WRITE = 'cloudflare.edge.write'

function Quiet({ children }: Readonly<{ children: string }>) {
  return (
    <p role="status" className="text-sm text-muted-foreground">
      {children}
    </p>
  )
}

function Row({
  label,
  value,
  changed,
  children,
}: Readonly<{
  label: string
  value: string
  changed: boolean
  children: React.ReactNode
}>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-lg bg-muted/40 px-3 py-2">
      <span className="w-32 shrink-0 text-sm font-medium">{label}</span>
      <span className="w-24 shrink-0 text-xs text-muted-foreground">
        {value}
      </span>
      <div className="flex flex-wrap items-center gap-1.5">{children}</div>
      {changed ? (
        <Badge variant="info" className="ml-auto">
          {t('security.staged')}
        </Badge>
      ) : null}
    </div>
  )
}

function Chips<T extends string>({
  label,
  options,
  value,
  disabled,
  render,
  onPick,
}: Readonly<{
  label: string
  options: readonly T[]
  value: T | ''
  disabled: boolean
  render: (o: T) => string
  onPick: (o: T) => void
}>) {
  return (
    <ul aria-label={label} className="flex flex-wrap gap-1.5">
      {options.map((o) => (
        <li key={o}>
          <button
            type="button"
            aria-pressed={value === o}
            disabled={disabled}
            className={`${chipClass(value === o)} disabled:opacity-50`}
            onClick={() => onPick(o)}
          >
            {render(o)}
          </button>
        </li>
      ))}
    </ul>
  )
}

function Toggle({
  label,
  checked,
  disabled,
  onChange,
}: Readonly<{
  label: string
  checked: boolean
  disabled: boolean
  onChange: (v: boolean) => void
}>) {
  return (
    <label className="flex items-center gap-2 text-xs">
      <Switch
        size="sm"
        aria-label={label}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
      />
      {label}
    </label>
  )
}

function SecurityForm({
  data,
  zoneId,
  zoneName,
  canWrite,
  reason,
}: Readonly<{
  data: ZoneSecurity
  zoneId: string
  zoneName: string
  canWrite: boolean
  reason: string
}>) {
  const { t } = useTranslation('cloudflareHub')
  const reasonId = useId()
  const [draft, setDraft] = useState<SecurityDraft>({})
  const [plan, setPlan] = useState<SecurityPlan | null>(null)
  const [error, setError] = useState('')
  const eff = effective(data, draft)
  const patch = buildPatch(data, draft)
  const empty = isPatchEmpty(patch)
  const preview = useMutation({
    mutationFn: () => previewSecurity(zoneId, patch),
    onSuccess: setPlan,
    onError: (e) => setError(securityErrorMessage(e, t)),
  })
  const set = (p: SecurityDraft) => setDraft((d) => ({ ...d, ...p }))
  const setHsts = (p: Partial<ZoneSecurity['hsts']>) =>
    set({ hsts: { ...eff.hsts, ...p } })
  const off = !canWrite
  const hstsLabel = data.hsts.enabled ? t('security.hstsOn') : t('security.off')
  const onOff = (v: boolean) => t(v ? 'security.on' : 'security.off')
  return (
    <div className="grid gap-2">
      <Row
        label={t('security.field.ssl')}
        value={t(`security.ssl.${data.ssl}`)}
        changed={patch.ssl !== undefined}
      >
        <Chips
          label={t('security.field.ssl')}
          options={SSL_MODES}
          value={eff.ssl}
          disabled={off}
          render={(o) => t(`security.ssl.${o}`)}
          onPick={(ssl) => set({ ssl })}
        />
      </Row>
      <Row
        label={t('security.field.always_https')}
        value={onOff(data.always_https)}
        changed={patch.always_https !== undefined}
      >
        <Toggle
          label={t('security.field.always_https')}
          checked={eff.always_https}
          disabled={off}
          onChange={(always_https) => set({ always_https })}
        />
      </Row>
      <Row
        label={t('security.field.min_tls')}
        value={t('security.tls', { version: data.min_tls })}
        changed={patch.min_tls !== undefined}
      >
        <Chips
          label={t('security.field.min_tls')}
          options={MIN_TLS}
          value={eff.min_tls}
          disabled={off}
          render={(o) => o}
          onPick={(min_tls) => set({ min_tls })}
        />
      </Row>
      <Row
        label={t('security.field.hsts')}
        value={hstsLabel}
        changed={patch.hsts !== undefined}
      >
        <Toggle
          label={t('security.hstsEnable')}
          checked={eff.hsts.enabled}
          disabled={off}
          onChange={(enabled) => setHsts({ enabled })}
        />
        <Chips
          label={t('security.maxAge')}
          options={HSTS_AGES.map((a) => a.id)}
          value={
            HSTS_AGES.find((a) => a.seconds === eff.hsts.max_age)?.id ?? ''
          }
          disabled={off || !eff.hsts.enabled}
          render={(id) => t(`security.age.${id}`)}
          onPick={(id) =>
            setHsts({
              max_age: HSTS_AGES.find((a) => a.id === id)?.seconds ?? 0,
            })
          }
        />
        <Toggle
          label={t('security.includeSubdomains')}
          checked={eff.hsts.include_subdomains}
          disabled={off || !eff.hsts.enabled}
          onChange={(include_subdomains) => setHsts({ include_subdomains })}
        />
        <Toggle
          label={t('security.preload')}
          checked={eff.hsts.preload}
          disabled={off || !eff.hsts.enabled}
          onChange={(preload) => setHsts({ preload })}
        />
        {eff.hsts.enabled && eff.hsts.preload ? (
          <p role="note" className="basis-full text-xs text-tone-warning">
            {t('security.preloadWarn')}
          </p>
        ) : null}
      </Row>
      <div className="flex flex-wrap items-center justify-end gap-2">
        {canWrite ? null : (
          <span id={reasonId} className="text-xs text-muted-foreground">
            {reason}
          </span>
        )}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={empty}
          onClick={() => {
            setDraft({})
            setError('')
          }}
        >
          {t('security.discard')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!canWrite || empty || preview.isPending}
          aria-describedby={canWrite ? undefined : reasonId}
          title={canWrite ? undefined : reason}
          onClick={() => {
            setError('')
            preview.mutate()
          }}
        >
          {preview.isPending ? t('security.checking') : t('security.review')}
        </Button>
      </div>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      {plan ? (
        <SecurityReviewSheet
          zoneId={zoneId}
          zoneName={zoneName}
          patch={patch}
          plan={plan}
          onClose={() => setPlan(null)}
          onApplied={() => {
            setPlan(null)
            setDraft({})
          }}
        />
      ) : null}
    </div>
  )
}

export default function SecurityTab({ canWrite, focus }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useCloudflareZones(true)
  const [picked, setPicked] = useState('')
  const list = zones.data?.zones ?? []
  const zone = list.find((z) => z.id === (picked || focus?.zone)) ?? list[0]
  const zoneId = zone?.id ?? ''
  const security = useZoneSecurity(zoneId)
  const hasGrant = useCloudflareCan(WRITE, `zone:${zoneId}`)
  const writable = canWrite && hasGrant
  const reason = canWrite ? t('security.needsGrant') : t('security.readOnly')
  if (zones.isPending) return <TableSkeleton columnCount={3} />
  if (zones.isError)
    return isSecurityUnavailable(zones.error) ? (
      <Quiet>{t('security.unavailable')}</Quiet>
    ) : (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        <span>{t('security.loadError')}</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void zones.refetch()}
        >
          {t('security.retry')}
        </Button>
      </div>
    )
  if (!zone)
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('security.noZones')}
        description={t('security.noZonesBody')}
      />
    )
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor="cf-security-zone" className="text-sm font-medium">
          {t('security.zone')}
        </label>
        <NativeSelect
          id="cf-security-zone"
          value={zone.id}
          onChange={(e) => setPicked(e.target.value)}
        >
          {list.map((z) => (
            <option key={z.id} value={z.id}>
              {z.name}
            </option>
          ))}
        </NativeSelect>
      </div>
      {security.isPending ? <TableSkeleton columnCount={3} /> : null}
      {security.isError ? (
        isSecurityUnavailable(security.error) ? (
          <Quiet>{t('security.unavailable')}</Quiet>
        ) : isSecurityNoAccess(security.error) ? (
          <Quiet>{t('security.noAccess')}</Quiet>
        ) : (
          <div
            role="alert"
            className="flex flex-wrap items-center gap-3 text-sm"
          >
            <span>{t('security.loadError')}</span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void security.refetch()}
            >
              {t('security.retry')}
            </Button>
          </div>
        )
      ) : null}
      {security.data ? (
        <SecurityForm
          key={zone.id}
          data={security.data}
          zoneId={zone.id}
          zoneName={zone.name}
          canWrite={writable}
          reason={reason}
        />
      ) : null}
    </div>
  )
}

// ref: 5643674cfca1
