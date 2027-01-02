import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  CpuGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { RelativeTime } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { HeroStat, HeroStats } from '@/components/ui/page-hero'
import { formatBytes } from '../../lib/format'
import { formatCpuPercent } from '../../lib/cpuAlerts'
import { useAppContainers } from '../../queries/appContainers'
import { currentRunning } from '../../queries/currentReplicas'
import { useAppTraffic } from '../../queries/appTraffic'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import {
  ERROR_RATE_DANGER,
  MEMORY_HIGH_RATIO,
  MIN_SAMPLE_REQUESTS,
  TRAFFIC_WINDOW_MINUTES,
} from './config'
import { rowView } from './deployState'
import { formatRate } from './trafficFormat'
import { usageRatio, type ResourceReading } from './useResourceReading'

type Target =
  | '/apps/$name/deploys'
  | '/apps/$name/health'
  | '/apps/$name/metrics'
  | '/apps/$name/traffic'

type Tone = 'accent' | 'success' | 'warning' | 'danger' | 'muted'

const ICON_TONE: Record<Tone, string> = {
  accent: 'text-tone-accent',
  success: 'text-tone-success',
  warning: 'text-tone-warning',
  danger: 'text-tone-danger',
  muted: 'text-muted-foreground',
}

function Fact({
  app,
  to,
  icon,
  tone = 'accent',
  label,
  value,
  hint,
}: Readonly<{
  app: string
  to: Target
  icon: ReactNode
  tone?: Tone
  label: string
  value: ReactNode
  hint: ReactNode
}>) {
  // Four tiles share a phone row, so the icon gives its space to the label there.
  return (
    <HeroStat
      icon={
        <span className={`${ICON_TONE[tone]} @max-md/hero:hidden`}>{icon}</span>
      }
      label={label}
      value={
        <>
          <span className="block">{value}</span>
          <span className="block max-w-40 text-xs font-normal text-muted-foreground @max-md/hero:sr-only">
            {hint}
          </span>
        </>
      }
      render={(props) => <Link to={to} params={{ name: app }} {...props} />}
    />
  )
}

function DeployFact({
  app,
  latest,
}: Readonly<{ app: string; latest?: DeployAttempt }>) {
  const { t } = useTranslation('appOverview')
  const status = latest?.status
  // An image deploy is stored "succeeded" before its rollout ends; rowView knows that.
  const state = latest ? rowView(latest, false).state : undefined
  return (
    <Fact
      app={app}
      to="/apps/$name/deploys"
      icon={<RocketGlassIcon />}
      tone={
        status === 'failed'
          ? 'danger'
          : state === 'succeeded'
            ? 'success'
            : status
              ? 'warning'
              : 'muted'
      }
      label={t('heroFacts.lastDeploy')}
      value={
        latest ? (
          <RelativeTime at={latest.finished_at ?? latest.started_at} live />
        ) : (
          t('heroFacts.never')
        )
      }
      hint={state ? t(`state.${state}`) : t('heroFacts.neverHint')}
    />
  )
}

function ReplicaFact({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appOverview')
  const { data, isPending, isError } = useAppContainers(app.name)
  const containers = data ?? []
  const running = currentRunning(containers)
  const checked = running.filter((c) => c.health)
  const healthy = checked.filter((c) => c.health?.status === 'healthy').length
  const restarts = containers.reduce((n, c) => n + (c.restart_count ?? 0), 0)
  const known = !isPending && !isError
  const short = known && running.length < app.replicas
  const hints = [
    app.suspended ? t('heroFacts.stopped') : null,
    checked.length > 0
      ? t('runningNow.healthy', { healthy, total: checked.length })
      : null,
    restarts > 0 ? t('runningNow.restarts', { restarts }) : null,
  ].filter(Boolean)
  return (
    <Fact
      app={app.name}
      to="/apps/$name/health"
      icon={<ServerGlassIcon />}
      tone={
        app.suspended || !known
          ? 'muted'
          : short || restarts > 0 || healthy < checked.length
            ? 'warning'
            : 'success'
      }
      label={t('replicas')}
      value={
        known
          ? t('heroFacts.running', {
              running: running.length,
              total: app.replicas,
            })
          : t('heroFacts.unknown')
      }
      hint={hints.length > 0 ? hints.join(', ') : t('heroFacts.runningHint')}
    />
  )
}

function ResourceFact({
  app,
  reading,
}: Readonly<{ app: string; reading: ResourceReading }>) {
  const { t } = useTranslation('appOverview')
  const { cpuNow, memNow, memLimit } = reading
  const memory =
    memNow === null
      ? t('heroFacts.noReading')
      : memLimit > 0
        ? t('heroFacts.memory', {
            used: formatBytes(memNow),
            limit: formatBytes(memLimit),
          })
        : t('heroFacts.memoryNoLimit', { used: formatBytes(memNow) })
  return (
    <Fact
      app={app}
      to="/apps/$name/metrics"
      icon={<CpuGlassIcon />}
      tone={
        cpuNow === null
          ? 'muted'
          : usageRatio(memNow, memLimit) >= MEMORY_HIGH_RATIO
            ? 'warning'
            : 'accent'
      }
      label={t('heroFacts.resources')}
      value={
        cpuNow === null ? t('heroFacts.unknown') : formatCpuPercent(cpuNow)
      }
      hint={memory}
    />
  )
}

function RequestFact({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('appOverview')
  const { data, isError } = useAppTraffic(app)
  const current = data?.hasTraffic ? data.current : undefined
  const rate = current ? formatRate(current.ratePerSec) : undefined
  const failing =
    current !== undefined &&
    current.requests >= MIN_SAMPLE_REQUESTS &&
    current.errorRate >= ERROR_RATE_DANGER
  return (
    <Fact
      app={app}
      to="/apps/$name/traffic"
      icon={<ActivityGlassIcon />}
      tone={failing ? 'danger' : current ? 'accent' : 'muted'}
      label={t('heroFacts.requests')}
      value={rate ? `${rate.value} ${rate.unit}` : t('heroFacts.unknown')}
      hint={
        isError
          ? null
          : current
            ? t('heroFacts.traffic', {
                errors: (current.errorRate * 100).toFixed(1),
                ms: Math.round(current.p95Ms),
              })
            : data
              ? t('heroFacts.noRequests', { minutes: TRAFFIC_WINDOW_MINUTES })
              : t('heroFacts.loading')
      }
    />
  )
}

/** Says why the Requests tile is empty and retries; a button cannot sit inside the tile link. */
export function TrafficRetry({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('appOverview')
  const { isError, refetch } = useAppTraffic(app)
  if (!isError) return null
  return (
    <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>{t('trafficUnavailable')}</span>
      <Button size="xs" variant="outline" onClick={() => void refetch()}>
        {t('trafficRetry')}
      </Button>
    </p>
  )
}

/** The four numbers that lead the overview; each links to its own page. */
export function HeroFacts({
  app,
  latest,
  reading,
  showResources,
  showRequests,
}: Readonly<{
  app: AppDetail
  latest?: DeployAttempt
  reading: ResourceReading
  showResources: boolean
  showRequests: boolean
}>) {
  const { t } = useTranslation('appOverview')
  return (
    <HeroStats label={t('liveTrafficLabel')}>
      <DeployFact app={app.name} latest={latest} />
      <ReplicaFact app={app} />
      {showResources ? <ResourceFact app={app.name} reading={reading} /> : null}
      {showRequests ? <RequestFact app={app.name} /> : null}
    </HeroStats>
  )
}
