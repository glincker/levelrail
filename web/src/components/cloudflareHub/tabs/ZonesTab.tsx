import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { EmptyState } from '@/components/ui/empty-state'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../../lib/apiError'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  CACHE_LEVELS,
  MIN_TLS,
  SSL_MODES,
  useChangeZoneSettings,
  useCloudflareZones,
  type CloudflareZone,
  type OnOff,
  type ZoneChangeResult,
  type ZoneSettings,
} from '../../../queries/cloudflareZones'
import { useInventoryList } from '../../../queries/cloudflareInventory'
import { CopyChip } from '../CopyChip'
import { ManagedByChip } from '../ManagedByChip'
import type { CloudflareTabProps } from '../tabRegistry'

interface Pending {
  zone: CloudflareZone
  patch: ZoneSettings
  preview: ZoneChangeResult
}

// Maps the documented status codes to a translated message plus an optional hint.
function useExplain() {
  const { t } = useTranslation('cloudflareHub')
  return (e: Error): { text: string; hint?: string } => {
    if (!(e instanceof ApiError)) return { text: e.message }
    if (e.code?.startsWith('step_up_')) {
      return { text: hubStepUpMessage(e, t) }
    }
    switch (e.status) {
      case 403:
        return { text: e.message, hint: t('zones.err403') }
      case 404:
        return { text: t('zones.err404') }
      case 409:
        return { text: t('zones.err409') }
      case 429:
        return { text: t('zones.err429'), hint: t('zones.retryHint') }
      case 502:
        return { text: t('zones.err502'), hint: t('zones.retryHint') }
      default:
        return { text: e.message }
    }
  }
}

function Row({
  label,
  children,
}: Readonly<{ label: string; children: React.ReactNode }>) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 py-1.5">
      <span className="text-sm">{label}</span>
      {children}
    </div>
  )
}

function Settings({
  zone,
  disabled,
  onChange,
}: Readonly<{
  zone: CloudflareZone
  disabled: boolean
  onChange: (patch: ZoneSettings) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const s = zone.settings
  const flip = (v: OnOff): OnOff => (v === 'on' ? 'off' : 'on')
  return (
    <div className="grid gap-x-8 px-3 pb-3 md:grid-cols-2">
      {s.ssl ? (
        <Row label={t('zones.ssl')}>
          <SegmentedControl
            aria-label={t('zones.ssl')}
            value={s.ssl}
            disabled={disabled}
            onValueChange={(ssl) => ssl !== s.ssl && onChange({ ssl })}
            options={SSL_MODES.map((m) => ({
              value: m,
              label: t(`zones.sslMode.${m}`),
            }))}
          />
        </Row>
      ) : null}
      {s.always_use_https ? (
        <Row label={t('zones.https')}>
          <Switch
            aria-label={t('zones.https')}
            checked={s.always_use_https === 'on'}
            disabled={disabled}
            onCheckedChange={() =>
              onChange({ always_use_https: flip(s.always_use_https as OnOff) })
            }
          />
        </Row>
      ) : null}
      {s.development_mode ? (
        <Row label={t('zones.devMode')}>
          <Switch
            aria-label={t('zones.devMode')}
            checked={s.development_mode === 'on'}
            disabled={disabled}
            onCheckedChange={() =>
              onChange({ development_mode: flip(s.development_mode as OnOff) })
            }
          />
        </Row>
      ) : null}
      {s.min_tls_version ? (
        <Row label={t('zones.minTls')}>
          <NativeSelect
            aria-label={t('zones.minTls')}
            value={s.min_tls_version}
            disabled={disabled}
            onChange={(e) =>
              onChange({
                min_tls_version: e.target.value as (typeof MIN_TLS)[number],
              })
            }
          >
            {MIN_TLS.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </NativeSelect>
        </Row>
      ) : null}
      {s.cache_level ? (
        <Row label={t('zones.cache')}>
          <NativeSelect
            aria-label={t('zones.cache')}
            value={s.cache_level}
            disabled={disabled}
            onChange={(e) =>
              onChange({
                cache_level: e.target.value as (typeof CACHE_LEVELS)[number],
              })
            }
          >
            {CACHE_LEVELS.map((v) => (
              <option key={v} value={v}>
                {t(`zones.cacheLevel.${v}`)}
              </option>
            ))}
          </NativeSelect>
        </Row>
      ) : null}
    </div>
  )
}

function ConfirmSheet({
  pending,
  busy,
  onCancel,
  onConfirm,
}: Readonly<{
  pending: Pending
  busy: boolean
  onCancel: () => void
  onConfirm: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const { plan } = pending.preview
  return (
    <ModalShell
      open={true}
      onOpenChange={(o) => !o && !busy && onCancel()}
      size="sm"
      title={t('zones.confirmTitle', { zone: pending.zone.name })}
      subtitle={
        plan.critical
          ? (plan.reason ?? t('zones.criticalDefault'))
          : t('zones.confirmBody')
      }
      focusBody
    >
      <div className="grid gap-4">
        <ul className="grid gap-1 font-mono text-xs">
          {plan.diff.map((d) => (
            <li key={d.field} className="flex flex-wrap gap-2">
              <span className="text-muted-foreground">{d.field}</span>
              <span>{String(d.before)}</span>
              <span aria-hidden="true">{'->'}</span>
              <span className="font-medium">{String(d.after)}</span>
            </li>
          ))}
        </ul>
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onCancel}>
            {t('zones.cancel')}
          </Button>
          <Button
            type="button"
            variant={plan.critical ? 'destructive' : 'default'}
            disabled={busy}
            onClick={onConfirm}
          >
            {plan.critical ? t('zones.confirmCritical') : t('zones.apply')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function ZoneRow({
  zone,
  open,
  canWrite,
  managedBy,
  onToggle,
  onChange,
}: Readonly<{
  managedBy?: string
  zone: CloudflareZone
  open: boolean
  canWrite: boolean
  onToggle: () => void
  onChange: (patch: ZoneSettings) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const hasSettings = Object.keys(zone.settings).length > 0
  const { ssl, development_mode: devMode } = zone.settings
  return (
    <li className="rounded-lg hover:bg-accent/40">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
        <button
          type="button"
          aria-expanded={open}
          onClick={onToggle}
          className="min-w-0 flex-1 truncate rounded-md text-left font-mono text-sm font-medium focus-visible:outline-2 focus-visible:outline-ring"
        >
          {zone.name}
        </button>
        <Badge variant={zone.status === 'active' ? 'success' : 'warning'}>
          {zone.status}
        </Badge>
        {ssl === 'flexible' || ssl === 'off' ? (
          <Badge variant="warning">{t('zones.weakSsl', { mode: ssl })}</Badge>
        ) : null}
        {devMode === 'on' ? (
          <Badge variant="muted">{t('zones.devOn')}</Badge>
        ) : null}
        {managedBy ? <ManagedByChip value={managedBy} /> : null}
        <span className="text-xs text-muted-foreground">{zone.plan}</span>
        {zone.nameservers[0] ? (
          <CopyChip scope={zone.nameservers.join(' ')} />
        ) : null}
      </div>
      {zone.status === 'pending' && zone.nameservers.length > 0 ? (
        <p className="px-3 pb-2 text-xs break-all text-muted-foreground">
          {t('zones.pending', { servers: zone.nameservers.join(', ') })}
        </p>
      ) : null}
      {open ? (
        hasSettings ? (
          <Settings zone={zone} disabled={!canWrite} onChange={onChange} />
        ) : (
          <p className="px-3 pb-3 text-xs text-muted-foreground">
            {t('zones.noSettings')}
          </p>
        )
      ) : null}
    </li>
  )
}

export default function ZonesTab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const { t: tc } = useTranslation('common')
  const explain = useExplain()
  const zones = useCloudflareZones(true)
  const change = useChangeZoneSettings()
  const inventory = useInventoryList('zones')
  const [openId, setOpenId] = useState('')
  const [pending, setPending] = useState<Pending | null>(null)
  const [error, setError] = useState<{ text: string; hint?: string } | null>(
    null,
  )
  const stepUp = useHubStepUp('cloudflare', (e) => {
    setPending(null)
    setError(explain(e instanceof Error ? e : new Error(String(e))))
  })
  if (zones.isPending) return <TableSkeleton columnCount={3} />
  if (zones.isError) {
    const e = explain(zones.error)
    return (
      <EmptyState
        kind="error"
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('zones.loadError')}
        description={e.hint ? `${e.text} ${e.hint}` : e.text}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              void zones.refetch()
            }}
          >
            {tc('routeError.unreachable.retry')}
          </Button>
        }
      />
    )
  }
  const list = zones.data.zones
  if (list.length === 0) {
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('dnsNoZones')}
        description={t('dnsNoZonesBody')}
      />
    )
  }
  // Every change is previewed first so the confirm sheet shows the exact diff.
  const propose = (zone: CloudflareZone, patch: ZoneSettings) => {
    setError(null)
    change.mutate(
      { zone: zone.id, patch: { ...patch, dry_run: true } },
      {
        onSuccess: (preview) => setPending({ zone, patch, preview }),
        onError: (e) => setError(explain(e)),
      },
    )
  }
  // A missing step-up grant asks once, then retries this same request.
  const apply = () => {
    if (!pending) return
    const { zone, patch, preview } = pending
    void stepUp.run(async () => {
      await change.mutateAsync({
        zone: zone.id,
        patch: { ...patch, dry_run: false },
      })
      setPending(null)
      toast.add({ type: 'success', title: t('zones.applied') })
    }, preview.plan.reason)
  }
  return (
    <div className="grid gap-2">
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.text}
          {error.hint ? (
            <span className="block text-xs text-muted-foreground">
              {error.hint}
            </span>
          ) : null}
        </p>
      ) : null}
      <ul
        aria-label={t('tabs.zones')}
        className="grid gap-0.5 rounded-xl bg-muted/40 p-1.5"
      >
        {list.map((zone) => (
          <ZoneRow
            key={zone.id}
            zone={zone}
            open={openId === zone.id}
            managedBy={
              inventory.data?.items.find((i) => i.cf_id === zone.id)?.managed_by
            }
            canWrite={canWrite && !change.isPending}
            onToggle={() => setOpenId(openId === zone.id ? '' : zone.id)}
            onChange={(patch) => propose(zone, patch)}
          />
        ))}
      </ul>
      {stepUp.dialog}
      {pending ? (
        <ConfirmSheet
          pending={pending}
          busy={change.isPending}
          onCancel={() => setPending(null)}
          onConfirm={apply}
        />
      ) : null}
    </div>
  )
}

// ref: 702fdc425f36
