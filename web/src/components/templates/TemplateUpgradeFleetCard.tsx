import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowUpGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  useApplyTemplateUpgrade,
  useBulkTemplateUpgrade,
  useTemplateUpgradeFleet,
  useTemplateUpgradePlan,
  type BulkUpgradeResponse,
  type TemplateUpgradeFleetItem,
  type TemplateUpgradeRun,
  type UpgradeRisk,
  type UpgradeRunState,
} from '../../queries/templateUpgrade'
import { TemplateUpgradeConfirm } from '../apps/TemplateUpgradeConfirm'
import { versionChanges } from './versionChanges'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { formatDateTime } from '@/lib/formatDate'

const RUNS_COLLAPSED = 6

type Tone = 'info' | 'success' | 'warning' | 'destructive' | 'muted'

const RISK_TONE: Record<UpgradeRisk, Tone> = {
  none: 'muted',
  low: 'success',
  medium: 'warning',
  high: 'destructive',
}

const STATE_TONE: Record<UpgradeRunState, Tone> = {
  watching: 'info',
  succeeded: 'success',
  rolled_back: 'warning',
  rollback_failed: 'destructive',
  refused: 'muted',
  interrupted: 'warning',
}

function AppLink({ name }: Readonly<{ name: string }>) {
  return (
    <Link
      to="/apps/$name"
      params={{ name }}
      className="truncate font-medium text-foreground hover:underline"
    >
      {name}
    </Link>
  )
}

function RowDialog({
  app,
  onClose,
}: Readonly<{ app: string; onClose: () => void }>) {
  const { t } = useTranslation('templateFleet')
  const plan = useTemplateUpgradePlan(app)
  const apply = useApplyTemplateUpgrade(app)
  if (plan.data?.has_changes && plan.data.blockers.length === 0) {
    return (
      <TemplateUpgradeConfirm
        plan={plan.data}
        apply={apply}
        open
        onOpenChange={(next) => {
          if (!next) onClose()
        }}
      />
    )
  }
  if (plan.isPending) return null
  return (
    <Alert variant="destructive" className="py-1.5">
      <AlertDescription className="flex flex-wrap items-center gap-2">
        {t('planUnavailable', { app })}
        <Button size="sm" variant="outline" onClick={onClose}>
          {t('dismiss')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

function FleetRow({
  item,
  disabled,
  onUpgrade,
}: Readonly<{
  item: TemplateUpgradeFleetItem
  disabled: boolean
  onUpgrade: () => void
}>) {
  const { t } = useTranslation('templateFleet')
  const change = versionChanges(item.from_version, item.to_version)
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5">
      <div className="flex min-w-0 flex-1 basis-64 flex-wrap items-baseline gap-x-2">
        <AppLink name={item.app_id} />
        <span className="text-xs text-muted-foreground">
          {item.template_id}
        </span>
        <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">
          <ClipReveal text={change} />
          {change}
        </span>
      </div>
      <Badge variant={RISK_TONE[item.risk]}>{t(`risk.${item.risk}`)}</Badge>
      <Button
        size="sm"
        variant="outline"
        disabled={disabled}
        aria-label={t('upgradeApp', { app: item.app_id })}
        onClick={onUpgrade}
      >
        {t('upgrade')}
      </Button>
    </li>
  )
}

function BulkUpgrade({
  apps,
  disabled,
}: Readonly<{ apps: ReadonlyArray<string>; disabled: boolean }>) {
  const { t } = useTranslation('templateFleet')
  const preview = useBulkTemplateUpgrade()
  const apply = useBulkTemplateUpgrade()
  const [plan, setPlan] = useState<BulkUpgradeResponse | null>(null)
  const planned = plan?.results.filter((r) => r.status === 'planned') ?? []
  const refused =
    apply.data?.results.filter((r) => r.status !== 'started') ?? []
  return (
    <>
      {apps.length > 0 ? (
        <Button
          size="sm"
          disabled={disabled || preview.isPending || apply.isPending}
          onClick={() => {
            apply.reset()
            preview.mutate({ apps }, { onSuccess: setPlan })
          }}
        >
          {t('bulk', { count: apps.length })}
        </Button>
      ) : null}
      {preview.isError ? (
        <p role="alert" className="basis-full text-xs text-destructive">
          {preview.error.message}
        </p>
      ) : null}
      {apply.data ? (
        <div role="status" className="basis-full text-xs text-muted-foreground">
          <p>
            {t('bulkStarted', {
              count: apply.data.results.length - refused.length,
            })}
          </p>
          {refused.map((r) => (
            <p key={r.app_id} className="text-destructive">
              {t('willSkip', { app: r.app_id, reason: r.message ?? '' })}
            </p>
          ))}
        </div>
      ) : null}
      <ConfirmDialog
        open={plan !== null}
        onOpenChange={(next) => {
          if (!next) setPlan(null)
        }}
        title={t('bulkTitle')}
        description={t('bulkBody')}
        consequences={plan?.results.map((r) =>
          r.status === 'planned'
            ? t('willUpgrade', { app: r.app_id })
            : t('willSkip', { app: r.app_id, reason: r.message ?? '' }),
        )}
        confirmLabel={t('bulk', { count: planned.length })}
        pendingLabel={t('starting')}
        pending={apply.isPending}
        confirmDisabled={planned.length === 0}
        error={apply.isError ? apply.error.message : null}
        onConfirm={() => {
          apply.mutate(
            { apps, confirmToken: plan?.confirm_token ?? '' },
            {
              onSuccess: () => {
                setPlan(null)
              },
            },
          )
        }}
      />
    </>
  )
}

function RecentRuns({
  runs,
}: Readonly<{ runs: ReadonlyArray<TemplateUpgradeRun> }>) {
  const { t } = useTranslation('templateFleet')
  const [all, setAll] = useState(false)
  const shown = all ? runs : runs.slice(0, RUNS_COLLAPSED)
  return (
    <div className="space-y-1">
      <h3 className="text-xs font-medium text-muted-foreground">
        {t('recent')}
      </h3>
      <ul className="flex flex-wrap gap-x-4 gap-y-1">
        {shown.map((run) => {
          const at = run.finished_at ?? run.started_at
          return (
            <li
              key={run.app_id}
              className="flex min-w-0 items-center gap-1.5 text-xs"
              title={run.message}
            >
              <AppLink name={run.app_id} />
              <Badge variant={STATE_TONE[run.state]}>
                {t(`state.${run.state}`)}
              </Badge>
              {at ? (
                <time dateTime={at} className="text-muted-foreground">
                  {formatDateTime(at)}
                </time>
              ) : null}
            </li>
          )
        })}
      </ul>
      {runs.length > RUNS_COLLAPSED ? (
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={all}
          onClick={() => {
            setAll(!all)
          }}
        >
          {all ? t('showFewer') : t('showAll', { count: runs.length })}
        </Button>
      ) : null}
    </div>
  )
}

/** Apps whose catalog template moved on, and how the latest upgrades ended. */
export default function TemplateUpgradeFleetCard() {
  const { t } = useTranslation('templateFleet')
  const { data, error } = useTemplateUpgradeFleet()
  const canDeploy = useCanDeploy()
  const [target, setTarget] = useState<string | null>(null)

  if (error && !data) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('loadFailed', { message: error.message })}
        </AlertDescription>
      </Alert>
    )
  }
  if (!data || (data.apps.length === 0 && data.recent_runs.length === 0)) {
    return null
  }
  const busy = new Set(
    data.recent_runs.filter((r) => r.state === 'watching').map((r) => r.app_id),
  )
  const bulkApps = data.apps
    .filter((a) => a.bulk_eligible && !busy.has(a.app_id))
    .slice(0, data.bulk_max_apps)
    .map((a) => a.app_id)
  return (
    <Card size="sm">
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <ArrowUpGlassIcon className="size-5 shrink-0" aria-hidden="true" />
          <h2 className="flex-1 text-sm font-medium">
            {data.apps.length > 0
              ? t('title', { count: data.apps.length })
              : t('upToDate')}
          </h2>
          <BulkUpgrade apps={bulkApps} disabled={!canDeploy} />
        </div>
        {data.apps.length > 0 ? (
          <ul aria-label={t('listLabel')} className="divide-y divide-border">
            {data.apps.map((item) => (
              <FleetRow
                key={item.app_id}
                item={item}
                disabled={!canDeploy || busy.has(item.app_id)}
                onUpgrade={() => {
                  setTarget(item.app_id)
                }}
              />
            ))}
          </ul>
        ) : null}
        {target ? (
          <RowDialog
            key={target}
            app={target}
            onClose={() => {
              setTarget(null)
            }}
          />
        ) : null}
        {data.recent_runs.length > 0 ? (
          <RecentRuns runs={data.recent_runs} />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 77474079b597
