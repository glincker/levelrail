import type { ComponentType, SVGProps } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  CertificateGlassIcon,
  DatabaseGlassIcon,
  FileTextGlassIcon,
  GlobeGlassIcon,
  LockGlassIcon,
  RouteGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  CAPABILITY_LINKS,
  CAPABILITY_SECONDARY,
  CAPABILITY_ORDER,
  createTokenUrl,
  featureState,
  findFeature,
  type CapabilityName,
} from '@/lib/cloudflareHub'
import { dnsZonesQueryOptions } from '../../../queries/dns'
import type { CloudflareFeature } from '../../../queries/cloudflareHub'
import {
  useInventorySummary,
  type InventorySummary,
} from '../../../queries/cloudflareInventory'
import { ConnectSteps } from '../ConnectSteps'
import { PostureCard } from '../protect/PostureCard'
import type { CloudflareTabProps } from '../tabRegistry'

type Glyph = ComponentType<SVGProps<SVGSVGElement>>
const ICONS: Record<CapabilityName, Glyph> = {
  dns: GlobeGlassIcon,
  tunnels: RouteGlassIcon,
  r2: DatabaseGlassIcon,
  pages: FileTextGlassIcon,
  workers: ZapGlassIcon,
  ssl: CertificateGlassIcon,
  access: LockGlassIcon,
}

function Capability({
  name,
  feature,
  tokenUrl,
  detail,
  onOpenTab,
}: Readonly<{
  detail?: string
  onOpenTab?: () => void
  name: CapabilityName
  feature: CloudflareFeature
  tokenUrl: string | undefined
}>) {
  const { t } = useTranslation('cloudflareHub')
  const Icon = ICONS[name]
  const state = featureState(feature)
  const needsScope = state !== 'ready' && feature.missing_scope !== ''
  return (
    <li className="flex items-center gap-3 rounded-lg px-3 py-2.5 transition-colors duration-150 hover:bg-accent motion-reduce:transition-none">
      <Icon
        aria-hidden="true"
        className={`size-5 shrink-0 ${state === 'ready' ? 'text-foreground' : 'text-muted-foreground'}`}
      />
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2 text-sm font-medium">
          {t(`features.${name}`)}
          <Badge
            variant={
              state === 'ready'
                ? 'success'
                : state === 'missing'
                  ? 'warning'
                  : 'muted'
            }
          >
            {t(`state.${state}`)}
          </Badge>
        </p>
        <p className="text-xs break-words text-muted-foreground">
          {needsScope
            ? t('needsScope', { scope: feature.missing_scope })
            : detail
              ? `${t(`unlocks.${name}`)} · ${detail}`
              : t(`unlocks.${name}`)}
        </p>
      </div>
      {state === 'ready' ? (
        (() => {
          const to = CAPABILITY_LINKS[name]
          const second = CAPABILITY_SECONDARY[name]
          if (onOpenTab) {
            return (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={onOpenTab}
              >
                {t('open')}
              </Button>
            )
          }
          if (to) {
            return (
              <Link
                to={to}
                className={buttonVariants({ size: 'sm', variant: 'ghost' })}
              >
                {t('open')}
              </Link>
            )
          }
          return second ? (
            <Link
              to={second.to}
              className={buttonVariants({ size: 'sm', variant: 'ghost' })}
            >
              {t(second.labelKey)}
            </Link>
          ) : null
        })()
      ) : needsScope ? (
        <a
          href={feature.edit_url || createTokenUrl(tokenUrl)}
          target="_blank"
          rel="noreferrer noopener"
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          {t('addScopeBtn')}
        </a>
      ) : null}
    </li>
  )
}

function DriftChip({
  inv,
  onOpen,
}: Readonly<{ inv: InventorySummary | undefined; onOpen: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  if (!inv || inv.drift === 0) return null
  return (
    <button
      type="button"
      onClick={onOpen}
      className="w-fit rounded-full bg-tone-warning-soft px-2.5 py-0.5 text-xs font-medium text-tone-warning focus-visible:outline-2 focus-visible:outline-ring"
    >
      {t('drift.openCount', { count: inv.drift })}
    </button>
  )
}

export default function OverviewTab({
  hub,
  canWrite,
  onSelectTab,
}: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useQuery({
    ...dnsZonesQueryOptions(),
    enabled: hub.connected,
  })
  const summary = useInventorySummary(hub.connected && hub.check !== undefined)
  if (!hub.connected || !hub.check) {
    return (
      <ConnectSteps
        tokenUrl={hub.help.token_url}
        disabled={!canWrite}
        permissions={hub.help.recommended_permissions}
      />
    )
  }
  const check = hub.check
  const cfZones = (zones.data?.zones ?? []).filter(
    (z) => z.provider === 'cloudflare',
  )
  const records = cfZones.reduce((n, z) => n + (z.record_count ?? 0), 0)
  const inv = summary.data
  const dnsDetail = inv
    ? `${t('zoneCount', { count: inv.zones })}, ${t('recordCount', { count: inv.dns_records })}`
    : cfZones.length > 0
      ? `${t('zoneCount', { count: cfZones.length })}, ${t('recordCount', { count: records })}`
      : undefined
  const detailFor = (name: CapabilityName) =>
    name === 'dns'
      ? dnsDetail
      : name === 'tunnels' && inv
        ? t('tunnelCount', {
            count: inv.tunnels.total,
            healthy: inv.tunnels.healthy,
          })
        : undefined
  return (
    <div className="grid gap-2">
      <PostureCard canWrite={canWrite} />
      <DriftChip inv={inv} onOpen={() => onSelectTab?.('drift')} />
      <ul
        aria-label={t('matrixTitle')}
        className="grid gap-x-2 rounded-xl bg-muted/40 p-1.5 lg:grid-cols-2"
      >
        {CAPABILITY_ORDER.map((name) => {
          const feature = findFeature(check, name)
          return feature ? (
            <Capability
              key={name}
              name={name}
              feature={feature}
              tokenUrl={hub.help.token_url}
              detail={detailFor(name)}
              onOpenTab={
                name === 'tunnels' && onSelectTab
                  ? () => onSelectTab('tunnels')
                  : undefined
              }
            />
          ) : null
        })}
      </ul>
      {check.permissions_readable ? null : (
        <p className="text-xs text-muted-foreground">{t('probeNote')}</p>
      )}
    </div>
  )
}

// ref: 6cf08c10356f
