import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { RouteGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { domainScope } from '../../../lib/standaloneDomain'
import {
  CARD_SURFACE,
  CardHead,
  StatusPill,
  type Tone,
} from '../overview/overviewTone'
import type { DnsFocus } from '../tabRegistry'
import {
  needsMapping,
  type MappedDomain,
  type MapState,
} from './domainMapModel'
import { HostnameCheck } from './HostnameCheck'
import { useDomainMap } from './useDomainMap'

const FixDomainsDialog = lazy(() =>
  import('../../domains/FixDomainsDialog').then((m) => ({
    default: m.FixDomainsDialog,
  })),
)

const TONE: Record<MapState, Tone> = {
  tunnel: 'success',
  proxied: 'success',
  dnsOnly: 'neutral',
  wildcard: 'neutral',
  missing: 'warning',
  conflict: 'danger',
  unknown: 'neutral',
}
const SHOWN = 8

const toTarget = (r: MappedDomain) => ({
  app: domainScope({ kind: r.kind, service_name: r.service }),
  domain: r.domain,
})

export function MapDialog({
  rows,
  onClose,
}: Readonly<{ rows: MappedDomain[]; onClose: () => void }>) {
  const client = useQueryClient()
  return (
    <Suspense fallback={null}>
      <FixDomainsDialog
        targets={rows.map(toTarget)}
        onClose={() => {
          void client.invalidateQueries({ queryKey: ['cloudflare'] })
          onClose()
        }}
      />
    </Suspense>
  )
}

export function DomainMapCard({
  canWrite,
  onSelectTab,
}: Readonly<{
  canWrite: boolean
  onSelectTab: (id: string, focus?: DnsFocus) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const map = useDomainMap()
  const [all, setAll] = useState(false)
  // Frozen at open so rows do not vanish while the dialog applies them.
  const [picked, setPicked] = useState<MappedDomain[] | null>(null)
  if (map.isError) return <LoadError error={map.error} onRetry={map.refetch} />
  if (map.isPending) return <Skeleton className="h-32 rounded-xl" />
  if (map.zones.length === 0) return null
  const rows = [...map.rows].sort(
    (a, b) => Number(needsMapping(b.state)) - Number(needsMapping(a.state)),
  )
  const open = rows.filter((r) => needsMapping(r.state))
  const shown = all ? rows : rows.slice(0, SHOWN)
  return (
    <section aria-label={t('map.title')} className={CARD_SURFACE}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <CardHead
          tone={open.length > 0 ? 'warning' : 'success'}
          icon={RouteGlassIcon}
          title={t('map.title')}
        />
        {open.length > 1 ? (
          <Button
            type="button"
            size="sm"
            disabled={!canWrite}
            onClick={() => setPicked(open)}
          >
            {t('map.mapAll', { count: open.length })}
          </Button>
        ) : null}
      </div>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('map.empty', {
            zones: map.zones.map((z) => z.name).join(', '),
          })}
        </p>
      ) : (
        <ul className="divide-y divide-border">
          {shown.map((r) => (
            <li
              key={r.domain}
              className="flex flex-wrap items-center gap-2 py-2"
            >
              <div className="min-w-0 flex-1 basis-full sm:basis-0">
                <p className="font-mono text-sm font-medium break-all">
                  {r.domain}
                </p>
                <p className="text-xs break-all text-muted-foreground">
                  {r.kind === 'standalone' ? t('map.standalone') : r.service}
                  {r.target ? ` · ${r.target}` : ''}
                </p>
              </div>
              <StatusPill tone={TONE[r.state]}>
                {t(`map.state.${r.state}`)}
              </StatusPill>
              {needsMapping(r.state) ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canWrite}
                  aria-label={t('map.mapOne', { domain: r.domain })}
                  onClick={() => setPicked([r])}
                >
                  {t('map.map')}
                </Button>
              ) : (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() =>
                    onSelectTab('dns', { zone: r.zoneId, q: r.domain })
                  }
                >
                  {t('map.records')}
                </Button>
              )}
              <HostnameCheck hostname={r.domain} app={toTarget(r).app} />
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap items-center gap-3 text-xs">
        {rows.length > SHOWN ? (
          <Button
            type="button"
            size="sm"
            variant="link"
            aria-expanded={all}
            onClick={() => setAll(!all)}
          >
            {all
              ? t('map.less')
              : t('map.more', { count: rows.length - SHOWN })}
          </Button>
        ) : null}
        <Link
          to="/domains"
          className="font-medium underline underline-offset-2"
        >
          {t('map.addDomain')}
        </Link>
      </div>
      {picked ? (
        <MapDialog rows={picked} onClose={() => setPicked(null)} />
      ) : null}
    </section>
  )
}

// ref: b748a564f453
