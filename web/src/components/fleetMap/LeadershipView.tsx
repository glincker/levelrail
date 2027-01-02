import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { MetricTile } from '@/components/kit/MetricTile'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { TONE, type Tone } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { EMPTY_FILTERS } from '../../lib/deploymentFilters'
import { formatMoney } from '../../lib/usageFormat'
import { deploymentKeys, fetchDeploymentPage } from '../../queries/deployments'
import { useNodeMoveHistory } from '../../queries/nodeMoves'
import { useUsageSettings } from '../../queries/usage'
import { Panel } from '../canvas/overview/Panel'
import { RiskChip } from '../canvas/zones/ZoneHeadline'
import type { ZoneRisk, ZoneServer } from '../canvas/zones/zoneModel'
import type { FleetEntry } from './fleetMapModel'
import {
  fleetChanges,
  monthlyCost,
  serversOnline,
  type ChangeKind,
} from './leadershipModel'

const DAY_MS = 86_400_000
const CHANGE_DAYS = Number(import.meta.env.VITE_FLEET_CHANGE_DAYS ?? 7)
const MAX_CHANGES = Number(import.meta.env.VITE_FLEET_MAX_CHANGES ?? 8)

const CHANGE_TONE: Record<ChangeKind, Tone> = {
  updated: 'success',
  updateFailed: 'danger',
  rolledBack: 'warning',
  moved: 'success',
  moving: 'info',
  moveFailed: 'danger',
}

export function LeadershipView({
  shown,
  servers,
  risks,
  unchecked,
}: {
  shown: FleetEntry[]
  servers: ZoneServer[]
  risks: ZoneRisk[]
  // Set while backups are unknown, so an empty list is not read as all clear.
  unchecked: boolean
}) {
  const { t } = useTranslation('fleetMap')
  const [since] = useState(() => Date.now() - CHANGE_DAYS * DAY_MS)
  const deploys = useQuery({
    queryKey: deploymentKeys.list(EMPTY_FILTERS, 'fleet-leadership'),
    queryFn: () => fetchDeploymentPage(EMPTY_FILTERS, ''),
  })
  const moves = useNodeMoveHistory()
  const prices = useUsageSettings()

  const changes = fleetChanges(
    deploys.data?.items ?? [],
    moves.data ?? [],
    shown,
    since,
  )
  const healthy = shown.filter((w) => w.status?.variant === 'success').length
  const failing = shown.filter(
    (w) => w.status?.variant === 'destructive',
  ).length
  const online = serversOnline(servers)
  const cost = monthlyCost(prices.data?.nodes ?? [])

  const ok = risks.length === 0
  const Icon = ok && !unchecked ? ShieldCheckGlassIcon : ShieldAlertGlassIcon
  const tone = TONE[ok && !unchecked ? 'success' : 'warning']
  const verdict = !ok
    ? t('lead.attention', { total: risks.length })
    : unchecked
      ? t('lead.unchecked')
      : t('lead.healthy')

  return (
    <div className="space-y-3">
      <div
        role="status"
        className={cn(
          'flex items-center gap-3 rounded-2xl border px-4 py-3',
          tone.border,
          tone.soft,
        )}
      >
        <Icon className={cn('size-7 shrink-0', tone.text)} aria-hidden="true" />
        <p className="text-lg font-semibold">{verdict}</p>
      </div>

      <div className="grid gap-3 sm:grid-cols-3">
        <MetricTile
          label={t('lead.running')}
          value={t('lead.ofTotal', { count: healthy, total: shown.length })}
          tone={failing ? 'danger' : 'success'}
          note={
            <p className="text-xs text-muted-foreground">
              {t('lead.failing', { total: failing })}
            </p>
          }
        />
        <MetricTile
          label={t('lead.online')}
          value={t('lead.ofTotal', { count: online, total: servers.length })}
          tone={online < servers.length ? 'danger' : 'success'}
        />
        <MetricTile
          label={t('lead.cost')}
          loading={prices.isPending}
          value={
            prices.data && cost.amount !== null
              ? formatMoney(cost.amount, prices.data.settings.currency)
              : t(prices.error ? 'lead.costHidden' : 'lead.costUnset')
          }
          note={
            prices.data ? (
              <p className="text-xs text-muted-foreground">
                {cost.unpriced > 0 ? (
                  <Link to="/usage" className="text-primary hover:underline">
                    {t('lead.addPrices', { total: cost.unpriced })}
                  </Link>
                ) : (
                  t('lead.allServers')
                )}
              </p>
            ) : null
          }
        />
      </div>

      <div className="grid items-start gap-3 lg:grid-cols-2">
        <Panel title={t('lead.risks')}>
          {ok ? (
            <p className="text-sm text-muted-foreground">{t('lead.noRisks')}</p>
          ) : (
            <ul className="max-h-96 space-y-2 overflow-y-auto">
              {risks.map((r) => (
                <li key={r.key}>
                  <RiskChip
                    risk={r}
                    className="flex w-full justify-between rounded-xl py-1.5"
                  />
                </li>
              ))}
            </ul>
          )}
        </Panel>
        <Panel title={t('lead.changes')}>
          {deploys.isPending || moves.isPending ? (
            <p className="text-sm text-muted-foreground">
              {t('lead.changesLoading')}
            </p>
          ) : deploys.error ? (
            <LoadError
              title={t('lead.changesError')}
              error={deploys.error}
              onRetry={() => void deploys.refetch()}
            />
          ) : moves.isError && !moves.data ? (
            <LoadError
              title={t('lead.changesError')}
              error={moves.error}
              onRetry={() => void moves.refetch()}
            />
          ) : changes.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('lead.noChanges')}
            </p>
          ) : (
            <ul className="divide-y divide-border">
              {changes.slice(0, MAX_CHANGES).map((c) => (
                <li
                  key={c.key}
                  className="flex items-center gap-2 py-2 text-sm"
                >
                  <span
                    className={cn(
                      'size-2 shrink-0 rounded-full',
                      TONE[CHANGE_TONE[c.kind]].solid,
                    )}
                    aria-hidden="true"
                  />
                  <Link
                    to={
                      c.workload === 'app'
                        ? '/apps/$name'
                        : '/databases/$name/overview'
                    }
                    params={{ name: c.name }}
                    className="min-w-0 break-words hover:underline"
                  >
                    {t(`lead.change.${c.kind}`, { name: c.name })}
                  </Link>
                  <span className="ml-auto shrink-0 text-muted-foreground">
                    <RelativeTime at={c.at} />
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>
    </div>
  )
}

// ref: 4596c8aa83ab
