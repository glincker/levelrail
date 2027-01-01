import { useEffect, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  CloudGlassIcon,
  ShieldAlertGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { TONE, type Tone } from '@/components/kit/tone'
import { Button, buttonVariants } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import { useScreenWakeLock } from '../../../hooks/useMapMode'
import { providerDisplayName } from '../../../lib/nodeProviders/displayName'
import { nodeProviderBrand } from '../../../lib/providerBrands'
import { failedDeploysQueryOptions } from '../../../queries/failedDeploys'
import type { ProjectTopologyNode } from '../../../types/projectTopology'
import { useCanvasHud } from '../../canvasShell/hudContext'
import { HudSlot } from '../../canvasShell/HudSlot'
import type { CanvasZonesView } from '../zones/useCanvasZonesView'
import { useZoneModel } from '../zones/useZoneModel'
import { capacityTone, zoneRisks } from '../zones/zoneModel'
import { RiskChip } from '../zones/ZoneHeadline'
import {
  BACKUP_BUCKETS,
  backupCounts,
  overviewRisks,
  projectCoverage,
  regionCapacity,
  type BackupBucket,
} from './overviewModel'
import { OverviewDeploys } from './OverviewDeploys'
import { Panel } from './Panel'
import { setVisibleInterval } from '../../../lib/pageVisibility'

const REFRESH_MS = Number(import.meta.env.VITE_OVERVIEW_REFRESH_MS ?? 30_000)

const BUCKET_TONE: Record<BackupBucket, Tone> = {
  verified: 'success',
  unverified: 'info',
  failing: 'danger',
  missing: 'warning',
}

export function CanvasOverview({
  projectId,
  nodes,
  wall,
  immersive,
  toolbar,
  onPresent,
  onExitPresent,
  onDrill,
}: {
  projectId: string
  nodes: ProjectTopologyNode[]
  wall: boolean
  immersive: boolean
  toolbar: ReactNode
  onPresent: () => void
  onExitPresent: () => void
  onDrill: (view: CanvasZonesView) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const hud = useCanvasHud()
  const queryClient = useQueryClient()
  const model = useZoneModel(nodes)
  const failed = useQuery({
    ...failedDeploysQueryOptions(),
    refetchInterval: REFRESH_MS,
    retry: false,
  })
  useScreenWakeLock(wall)

  // A wall screen is never touched, so it has to refresh itself.
  useEffect(() => {
    if (!wall) return
    const stop = setVisibleInterval(() => {
      void queryClient.refetchQueries({ type: 'active' })
    }, REFRESH_MS)
    const exit = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (document.fullscreenElement) void document.exitFullscreen()
      onExitPresent()
    }
    window.addEventListener('keydown', exit)
    return () => {
      stop()
      window.removeEventListener('keydown', exit)
    }
  }, [wall, queryClient, onExitPresent])

  if (model.pending) {
    return (
      <p role="status" className="p-4 text-sm text-muted-foreground">
        {t('overview.loading')}
      </p>
    )
  }

  const resources = nodes.filter(
    (n) => !n.draft && !n.ghost && (n.kind === 'app' || n.kind === 'database'),
  )
  const running = resources.filter(
    (n) =>
      (
        model.workloads.find((w) => w.kind === n.kind && w.name === n.label)
          ?.status ?? n.status
      )?.variant === 'success',
  ).length
  const rows = projectCoverage(
    model.coverage.data?.resources ?? [],
    model.workloads,
  )
  const appNames = new Set(
    resources.filter((n) => n.kind === 'app').map((n) => n.label),
  )
  const risks = overviewRisks(
    // Only servers this project uses; the rest of the fleet is not its health.
    [
      ...zoneRisks(
        model.servers.filter((s) => s.workloads.length > 0),
        rows,
      ),
      ...model.domainRisks,
    ],
    rows,
    (failed.data ?? [])
      .map((d) => d.service_name)
      .filter((name) => appNames.has(name)),
    nodes,
  )
  const empty = resources.length === 0
  // No risks is only good news once every check has answered.
  const unchecked =
    failed.isError ||
    failed.data === undefined ||
    model.coverage.isError ||
    model.coverage.data === undefined
  const unknown = !empty && risks.length === 0 && unchecked
  const ok = risks.length === 0 && !unknown
  const retryable = failed.isError || model.coverage.isError
  const counts = backupCounts(rows)
  const used = model.zones
    .map((zone) => ({
      ...zone,
      regions: zone.regions.filter((r) =>
        r.servers.some((s) => s.workloads.length > 0),
      ),
    }))
    .filter((zone) => zone.regions.length > 0)
  const HeroIcon = ok ? ShieldCheckGlassIcon : ShieldAlertGlassIcon

  const drill = (view: CanvasZonesView, label: string) =>
    wall ? null : (
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="max-sm:h-11"
        onClick={() => onDrill(view)}
      >
        {label}
      </Button>
    )

  return (
    <div
      className={cn(
        'min-h-0 flex-1 overflow-y-auto bg-muted/20 p-3 max-sm:p-2',
        immersive && !wall && 'pt-(--hud-top,0px)',
        wall && 'p-6',
      )}
    >
      {hud && !wall ? <HudSlot name="top-center">{toolbar}</HudSlot> : null}
      <div className={cn('mx-auto space-y-3', !wall && 'max-w-6xl')}>
        {(!hud && !wall) || wall ? (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>{wall ? null : toolbar}</div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:h-11"
              onClick={wall ? onExitPresent : onPresent}
            >
              {t(wall ? 'overview.exitPresent' : 'overview.present')}
            </Button>
          </div>
        ) : (
          <div className="flex justify-end">
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:h-11"
              onClick={onPresent}
            >
              {t('overview.present')}
            </Button>
          </div>
        )}

        <div className="glass glass-regular flex flex-wrap items-center gap-4 rounded-3xl p-5 shadow-xl max-sm:p-4">
          <HeroIcon
            className={cn(
              'size-12 shrink-0',
              empty || unknown
                ? 'text-muted-foreground'
                : ok
                  ? TONE.success.text
                  : TONE.warning.text,
              wall && 'size-20',
            )}
            aria-hidden="true"
          />
          <div role="status" className="min-w-0 flex-1">
            <p
              className={cn(
                'text-2xl font-semibold text-balance',
                wall && 'text-5xl',
              )}
            >
              {empty
                ? t('overview.headline.empty')
                : unknown
                  ? t('overview.headline.unknown')
                  : ok
                    ? t('overview.headline.ok')
                    : t('overview.headline.attention', { total: risks.length })}
            </p>
            {empty ? null : (
              <p
                className={cn(
                  'text-base text-muted-foreground',
                  wall && 'mt-2 text-2xl',
                )}
              >
                {t('overview.running', {
                  running,
                  total: resources.length,
                })}
              </p>
            )}
          </div>
          {unknown && retryable && !wall ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:h-11"
              onClick={() => {
                void failed.refetch()
                void model.coverage.refetch()
              }}
            >
              {t('overview.retry')}
            </Button>
          ) : null}
        </div>

        {model.loadError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('overview.loadError', { reason: model.loadError })}
          </p>
        ) : null}

        <div className="grid gap-3 lg:grid-cols-2">
          {risks.length === 0 ? null : (
            <Panel
              title={t('overview.attention')}
              action={drill('map', t('overview.seeMap'))}
              className="lg:col-span-2"
            >
              <ul className="grid gap-2 md:grid-cols-2">
                {risks.map((r) => (
                  <li key={r.key}>
                    <RiskChip
                      risk={r}
                      className="flex min-h-11 w-full justify-between rounded-xl py-1.5"
                    />
                  </li>
                ))}
              </ul>
            </Panel>
          )}

          {model.coverage.data ? (
            <Panel
              title={t('overview.backups.title')}
              action={
                wall ? null : (
                  <Link
                    to="/backups"
                    className={cn(
                      buttonVariants({ variant: 'outline', size: 'sm' }),
                      'max-sm:h-11',
                    )}
                  >
                    {t('overview.backups.open')}
                  </Link>
                )
              }
            >
              {rows.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('overview.backups.nothing')}
                </p>
              ) : (
                <>
                  <p className="text-sm text-muted-foreground">
                    {t('overview.backups.summary', {
                      covered: counts.verified + counts.unverified,
                      total: rows.length,
                    })}
                  </p>
                  <dl className="grid grid-cols-2 gap-2">
                    {BACKUP_BUCKETS.map((b) => {
                      const tone = TONE[BUCKET_TONE[b]]
                      return (
                        <div
                          key={b}
                          className={cn(
                            'flex flex-col-reverse rounded-2xl border p-3',
                            counts[b] > 0
                              ? cn(tone.border, tone.soft)
                              : 'border-border',
                          )}
                        >
                          <dt className="text-sm text-muted-foreground">
                            {t(`overview.backups.${b}`)}
                          </dt>
                          <dd className="text-2xl font-semibold tabular-nums">
                            {counts[b]}
                          </dd>
                        </div>
                      )
                    })}
                  </dl>
                </>
              )}
            </Panel>
          ) : null}

          <OverviewDeploys projectId={projectId} />

          {used.length > 0 ? (
            <Panel
              title={t('overview.places.title')}
              action={drill('servers', t('overview.seeServers'))}
              className="lg:col-span-2"
            >
              <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {used.flatMap((zone) =>
                  zone.regions.map((region) => {
                    const brand = nodeProviderBrand(zone.provider)
                    const here = region.servers.reduce(
                      (n, s) => n + s.workloads.length,
                      0,
                    )
                    return (
                      <li
                        key={`${zone.provider}:${region.region}`}
                        className="space-y-2 rounded-2xl border border-border bg-muted/40 p-3"
                      >
                        <div className="flex items-center gap-2">
                          {isBrandIconName(brand) ? (
                            <BrandIcon
                              name={brand}
                              className="size-6"
                              aria-hidden
                            />
                          ) : (
                            <CloudGlassIcon
                              className="size-6"
                              aria-hidden="true"
                            />
                          )}
                          <h3 className="min-w-0 text-base font-semibold">
                            <span>
                              {zone.provider
                                ? providerDisplayName({
                                    provider: zone.provider,
                                  })
                                : t('zones.unlabeledCloud')}
                            </span>
                            {region.region ? (
                              <span className="font-normal text-muted-foreground">
                                {' '}
                                {region.region}
                              </span>
                            ) : null}
                          </h3>
                        </div>
                        <p className="text-sm text-muted-foreground">
                          {t('overview.places.counts', {
                            servers: region.servers.length,
                            workloads: here,
                          })}
                        </p>
                        {regionCapacity(
                          region,
                          model.allocations.data?.nodes ?? [],
                        ).map((c) => (
                          <label key={c.kind} className="block text-sm">
                            <span className="flex justify-between gap-2">
                              <span>{t(`overview.places.${c.kind}`)}</span>
                              <span className="tabular-nums">{c.percent}%</span>
                            </span>
                            <progress
                              max={100}
                              value={Math.min(100, c.percent)}
                              className={cn(
                                'h-1.5 w-full appearance-none overflow-hidden rounded-full [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:rounded-full',
                                {
                                  neutral:
                                    '[&::-moz-progress-bar]:bg-tone-success-solid [&::-webkit-progress-value]:bg-tone-success-solid',
                                  warning:
                                    '[&::-moz-progress-bar]:bg-tone-warning-solid [&::-webkit-progress-value]:bg-tone-warning-solid',
                                  danger:
                                    '[&::-moz-progress-bar]:bg-tone-danger-solid [&::-webkit-progress-value]:bg-tone-danger-solid',
                                }[capacityTone(c.percent)],
                              )}
                            />
                          </label>
                        ))}
                      </li>
                    )
                  }),
                )}
              </ul>
              <p className="text-sm text-muted-foreground">
                {t('overview.places.hint')}
              </p>
            </Panel>
          ) : null}
        </div>
      </div>
    </div>
  )
}

// ref: 6a5e836e5876
