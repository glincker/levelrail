import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { TONE, type Tone } from '@/components/kit/tone'
import { HealthRow, type HealthState } from '@/components/ui/health-row'
import { allocateWidths, widthClass } from '@/components/dashboard/widthClass'
import { cn } from '@/lib/utils'
import {
  useBackupsSummary,
  useCloudSummary,
  useSecuritySummary,
  useSloSummary,
} from '@/queries/fleetSummaries'
import { BigStat, Muted, WidgetSkeleton } from './parts'

const SEVERITIES = [
  { key: 'critical', tone: 'danger' },
  { key: 'high', tone: 'warning' },
  { key: 'medium', tone: 'info' },
  { key: 'low', tone: 'neutral' },
] as const satisfies readonly { key: string; tone: Tone }[]

const CLOUD_BRANDS: Record<string, BrandIconName> = {
  aws: 'aws',
  oracle: 'oracle',
  digitalocean: 'digitalocean',
}

const DAY_SECONDS = 86400

function Chip({ tone, children }: { tone: Tone; children: string }) {
  return (
    <span
      className={cn(
        'inline-flex items-center rounded-full px-2 py-0.5 text-xs tabular-nums',
        TONE[tone].soft,
        TONE[tone].text,
      )}
    >
      {children}
    </span>
  )
}

function Led({ state }: { state: HealthState }) {
  return <span aria-hidden="true" data-state={state} className="glinr-led" />
}

function TimeLine({ label, at }: { label: string; at?: string }) {
  const { t } = useTranslation('dashboards')
  return (
    <div className="flex items-center justify-between gap-2 text-xs">
      <span className="text-muted-foreground">{label}</span>
      <span className="tabular-nums">
        {at ? <RelativeTime at={at} /> : t('summary.never')}
      </span>
    </div>
  )
}

const linkClass =
  'rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none'

/** Protected against unprotected resources, last results and the latest restore drill. */
export function BackupsSummaryWidget() {
  const { t } = useTranslation('dashboards')
  const q = useBackupsSummary()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const s = q.data
  if (s.total === 0) return <Muted>{t('summary.backups.empty')}</Muted>
  const widths = allocateWidths([s.protected, s.unprotected], s.total)
  let drill: HealthState = 'warn'
  if (s.last_drill_status === 'passed') drill = 'ok'
  else if (s.last_drill_status === 'failed') drill = 'fault'
  const drillText = s.last_drill_at
    ? t(`summary.backups.drill.${s.last_drill_status ?? 'unknown'}`, {
        defaultValue: t('summary.backups.drill.unknown'),
      })
    : t('summary.backups.drill.none')
  return (
    <div className="space-y-3">
      <div
        role="img"
        aria-label={t('summary.backups.barLabel', {
          protected: s.protected,
          unprotected: s.unprotected,
        })}
        className="flex h-2 w-full overflow-hidden rounded-full bg-muted"
      >
        <div
          className={cn(
            'h-full',
            TONE.success.solid,
            widthClass(widths[0] ?? 0),
          )}
        />
        <div
          className={cn(
            'h-full',
            TONE.warning.solid,
            widthClass(widths[1] ?? 0),
          )}
        />
      </div>
      <div className="flex flex-wrap gap-x-6 gap-y-2">
        <BigStat
          value={s.protected}
          label={t('summary.backups.protected')}
          tone="success"
        />
        <BigStat
          value={s.unprotected}
          label={t('summary.backups.unprotected')}
          tone={s.unprotected > 0 ? 'warning' : undefined}
        />
        <BigStat
          value={s.failing}
          label={t('summary.backups.failing')}
          tone={s.failing > 0 ? 'danger' : undefined}
        />
      </div>
      <div className="space-y-1">
        <TimeLine
          label={t('summary.backups.lastSuccess')}
          at={s.last_success_at}
        />
        <TimeLine
          label={t('summary.backups.lastFailure')}
          at={s.last_failure_at}
        />
        {s.oldest_latest_backup_at ? (
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="text-muted-foreground">
              {t('summary.backups.stalest')}
            </span>
            <span className="tabular-nums">
              {t('summary.backups.days', {
                count: Math.floor(s.oldest_latest_age_seconds / DAY_SECONDS),
              })}
            </span>
          </div>
        ) : null}
        <div className="flex items-center justify-between gap-2 text-xs">
          <span className="text-muted-foreground">
            {t('summary.backups.lastDrill')}
          </span>
          <span className="flex items-center gap-2">
            <Led state={drill} />
            <span>{drillText}</span>
            {s.last_drill_at ? <RelativeTime at={s.last_drill_at} /> : null}
          </span>
        </div>
      </div>
      <Link to="/backups" className={cn('text-xs', linkClass)}>
        {t('summary.backups.open')}
      </Link>
    </div>
  )
}

function gradeTone(score: number): Tone {
  if (score >= 80) return 'success'
  if (score >= 50) return 'warning'
  return 'danger'
}

/** Posture score and grade, findings by severity, exposure and policy state. */
export function SecuritySummaryWidget() {
  const { t } = useTranslation('dashboards')
  const q = useSecuritySummary()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const s = q.data
  const tone = gradeTone(s.score)
  return (
    <div className="space-y-3">
      <div className="flex items-center gap-4">
        <div
          className={cn(
            'flex size-14 shrink-0 flex-col items-center justify-center rounded-lg',
            TONE[tone].soft,
            TONE[tone].text,
          )}
        >
          <span className="text-xl leading-none font-semibold">{s.grade}</span>
          <span className="text-xs tabular-nums">{s.score}</span>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {SEVERITIES.map((x) => (
            <Chip key={x.key} tone={s.counts[x.key] > 0 ? x.tone : 'neutral'}>
              {t(`summary.security.${x.key}`, { count: s.counts[x.key] })}
            </Chip>
          ))}
          <Chip tone="success">
            {t('summary.security.passing', { count: s.counts.passing })}
          </Chip>
        </div>
      </div>
      {s.exposure ? (
        <div className="flex flex-wrap gap-1.5">
          <Chip tone={s.exposure.attention > 0 ? 'warning' : 'neutral'}>
            {t('summary.security.exposed', { count: s.exposure.attention })}
          </Chip>
          <Chip tone={s.exposure.docker_api > 0 ? 'danger' : 'neutral'}>
            {t('summary.security.dockerApi', { count: s.exposure.docker_api })}
          </Chip>
        </div>
      ) : null}
      <div className="flex flex-wrap gap-1.5">
        <Chip tone={s.policy.new_device_approval ? 'success' : 'neutral'}>
          {t(
            s.policy.new_device_approval
              ? 'summary.security.approvalOn'
              : 'summary.security.approvalOff',
          )}
        </Chip>
        <Chip tone="neutral">
          {t('summary.security.tokenDays', {
            count: s.policy.max_token_lifetime_days,
          })}
        </Chip>
      </div>
      <Link to="/security" className={cn('text-xs', linkClass)}>
        {t('summary.security.open')}
      </Link>
    </div>
  )
}

/** Burn alerts firing, paging and healthy, with the apps burning fastest. */
export function SloSummaryWidget() {
  const { t } = useTranslation('dashboards')
  const q = useSloSummary()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const s = q.data
  if (s.rules === 0) return <Muted>{t('summary.slo.empty')}</Muted>
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-x-6 gap-y-2">
        <BigStat
          value={s.firing}
          label={t('summary.slo.firing')}
          tone={s.firing > 0 ? 'warning' : undefined}
        />
        <BigStat
          value={s.paging}
          label={t('summary.slo.paging')}
          tone={s.paging > 0 ? 'danger' : undefined}
        />
        <BigStat
          value={s.healthy}
          label={t('summary.slo.healthy')}
          tone="success"
        />
      </div>
      {s.worst.length === 0 ? (
        <Muted>{t('summary.slo.noneBurning')}</Muted>
      ) : (
        <ul className="divide-y divide-border">
          {s.worst.map((a) => {
            const state: HealthState = a.page
              ? 'fault'
              : a.firing
                ? 'warn'
                : 'ok'
            return (
              <HealthRow
                key={a.app}
                state={state}
                stateText={t(`k8s.state.${state}`)}
                title={
                  <Link
                    to="/apps/$name/overview"
                    params={{ name: a.app }}
                    className={linkClass}
                  >
                    {a.app}
                  </Link>
                }
                reason={t('summary.slo.burn', {
                  burn: a.max_burn.toFixed(1),
                  objective: a.objective,
                })}
              />
            )
          })}
        </ul>
      )}
    </div>
  )
}

function accountState(status: string): HealthState {
  if (status === 'active') return 'ok'
  if (status === 'error') return 'fault'
  return 'warn'
}

/** Connected cloud accounts per provider, with status and last verification. */
export function CloudSummaryWidget() {
  const { t } = useTranslation('dashboards')
  const q = useCloudSummary()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const s = q.data
  if (s.total === 0) return <Muted>{t('summary.cloud.empty')}</Muted>
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-1.5">
        {s.providers.map((p) => {
          const brand = CLOUD_BRANDS[p.provider]
          return (
            <span
              key={p.provider}
              className="inline-flex items-center gap-1.5 rounded-full bg-muted px-2 py-0.5 text-xs"
            >
              {brand ? (
                <BrandIcon name={brand} className="size-3.5 shrink-0" />
              ) : null}
              <span>{p.provider}</span>
              <span className="tabular-nums">{p.accounts}</span>
            </span>
          )
        })}
      </div>
      <ul className="divide-y divide-border">
        {s.accounts.map((a) => {
          const state = accountState(a.status)
          return (
            <HealthRow
              key={a.id}
              state={state}
              stateText={t(`summary.cloud.status.${state}`)}
              title={
                <span className="inline-flex items-center gap-1.5">
                  {CLOUD_BRANDS[a.provider] ? (
                    <BrandIcon
                      name={CLOUD_BRANDS[a.provider] as BrandIconName}
                      className="size-4 shrink-0"
                    />
                  ) : null}
                  {a.label}
                </span>
              }
              reason={
                a.last_verified_at ? (
                  <>
                    {t('summary.cloud.verified')}{' '}
                    <RelativeTime at={a.last_verified_at} />
                  </>
                ) : (
                  t('summary.cloud.neverVerified')
                )
              }
            />
          )
        })}
      </ul>
    </div>
  )
}
