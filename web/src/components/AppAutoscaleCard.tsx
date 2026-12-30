import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  autoscaleQueryOptions,
  isGaugeMetric,
  isQueueMetric,
  useAutoscaleActions,
  type Autoscale,
  type AutoscalePolicyFields,
} from '../queries/autoscale'
import { InfoTip } from '@/components/kit'
import { AutoscaleForm } from './autoscale/AutoscaleForm'
import { AutoscaleHistory } from './autoscale/AutoscaleHistory'

const REASONS = [
  'Pending',
  'WithinTarget',
  'ScaledUp',
  'ScaledDown',
  'MetricsUnavailable',
  'CooldownActive',
  'Stabilizing',
  'NoCapacity',
  'SpendCapPaused',
  'AtMaximum',
  'AtMinimum',
  'BoundsCorrected',
  'Suspended',
  'ScaleFailed',
  'Flapping',
  'DisruptionBudget',
] as const
type Reason = (typeof REASONS)[number]

function isReason(r: string): r is Reason {
  return (REASONS as readonly string[]).includes(r)
}

const NEXT_STEPS = [
  'no_capacity',
  'spend_cap',
  'no_metrics',
  'max_replicas',
  'global_ceiling',
] as const
type NextStep = (typeof NEXT_STEPS)[number]

function nextStep(by: string, flapping: boolean): NextStep | 'flapping' | null {
  if ((NEXT_STEPS as readonly string[]).includes(by)) return by as NextStep
  return flapping ? 'flapping' : null
}

// Only the policy fields: the server rejects the live ones on PUT.
function withMax(p: Autoscale, max: number): AutoscalePolicyFields {
  return {
    min_replicas: p.min_replicas,
    max_replicas: max,
    metric: p.metric,
    target: p.target,
    scale_up_tolerance_pct: p.scale_up_tolerance_pct,
    scale_down_tolerance_pct: p.scale_down_tolerance_pct,
    scale_up_cooldown_secs: p.scale_up_cooldown_secs,
    scale_down_cooldown_secs: p.scale_down_cooldown_secs,
    stabilization_secs: p.stabilization_secs,
    max_step_up: p.max_step_up,
    max_step_down: p.max_step_down,
    schedules: p.schedules,
  }
}

function NextStepAction({
  appName,
  step,
  policy,
  pending,
  onRaise,
}: {
  appName: string
  step: NextStep | 'flapping'
  policy: Autoscale
  pending: boolean
  onRaise: (fields: AutoscalePolicyFields) => void
}) {
  const { t } = useTranslation('autoscale')
  if (step === 'max_replicas') {
    const n = policy.max_replicas + 1
    return (
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={pending}
        onClick={() => onRaise(withMax(policy, n))}
      >
        {t('fix.raiseMax', { n })}
      </Button>
    )
  }
  const link =
    step === 'no_capacity' ? (
      <Link to="/nodes">{t('fix.addServer')}</Link>
    ) : step === 'spend_cap' ? (
      <Link to="/costs">{t('fix.budget')}</Link>
    ) : step === 'no_metrics' ? (
      <Link to="/apps/$name/logs" params={{ name: appName }}>
        {t('fix.logs')}
      </Link>
    ) : null
  return link ? (
    <Button size="sm" variant="outline" nativeButton={false} render={link} />
  ) : null
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium tabular-nums">{value}</dd>
    </div>
  )
}

function Summary({ policy }: { policy: Autoscale }) {
  const { t } = useTranslation('autoscale')
  const gauge = isGaugeMetric(policy.metric)
  // Gauge metrics carry the app's own name and have no percent unit.
  const metricLabel = isGaugeMetric(policy.metric)
    ? policy.metric.slice('gauge:'.length)
    : isQueueMetric(policy.metric)
      ? policy.metric.slice('queue:'.length)
      : t(`metric.${policy.metric}`)
  const unit =
    policy.metric === 'requests_per_replica'
      ? t('form.perSecond')
      : gauge
        ? t('form.gaugeUnit')
        : isQueueMetric(policy.metric)
          ? t('form.queueUnit')
          : '%'
  const metric = policy.value_known
    ? t('stats.metricValue', {
        value: policy.value.toFixed(1),
        target: policy.target,
        unit,
      })
    : t('stats.metricUnknown')
  return (
    <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <Stat
        label={t('stats.replicas')}
        value={t('stats.replicasValue', {
          current: policy.current,
          desired: policy.desired,
        })}
      />
      <Stat
        label={t('stats.range')}
        value={t('stats.rangeValue', {
          min: policy.min_replicas,
          max: policy.effective_max,
        })}
      />
      <Stat label={metricLabel} value={metric} />
      <Stat
        label={t('stats.band')}
        value={t('stats.bandValue', {
          up: policy.scale_up_tolerance_pct,
          down: policy.scale_down_tolerance_pct,
        })}
      />
    </dl>
  )
}

/** AppAutoscaleCard shows an app's replica autoscaler, its latest decision and history, and lets the operator set, change or remove the policy. */
export function AppAutoscaleCard({ appName }: { appName: string }) {
  const { t } = useTranslation('autoscale')
  const query = useQuery(autoscaleQueryOptions(appName))
  const { save, clear } = useAutoscaleActions(appName)
  const [editing, setEditing] = useState(false)
  const policy = query.data ?? null

  let body
  if (query.isPending) {
    body = <Skeleton className="h-16 w-full" aria-label={t('loading')} />
  } else if (query.isError) {
    body = (
      <Alert variant="destructive" role="alert">
        <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
          <span>{t('loadError')}</span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void query.refetch()}
          >
            {t('retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  } else if (editing || (!policy && save.isPending)) {
    body = (
      <AutoscaleForm
        appName={appName}
        policy={policy}
        pending={save.isPending}
        serverError={save.error?.message ?? null}
        onCancel={() => {
          save.reset()
          setEditing(false)
        }}
        onSave={(fields) =>
          save.mutate(fields, {
            onSuccess: () => {
              setEditing(false)
              toast.add({ title: t('toast.saved'), type: 'success' })
            },
          })
        }
      />
    )
  } else if (!policy) {
    body = (
      <EmptyState
        compact
        icon={<LayersGlassIcon className="size-6" />}
        title={t('empty.title')}
        description={t('empty.body')}
        action={
          <Button type="button" size="sm" onClick={() => setEditing(true)}>
            {t('empty.action')}
          </Button>
        }
      />
    )
  } else {
    const reason = policy.condition.reason
    const step = nextStep(policy.blocked_by, policy.flapping)
    body = (
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Badge variant={policy.condition.healthy ? 'success' : 'warning'}>
            {isReason(reason) ? t(`reason.${reason}`) : reason}
          </Badge>
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setEditing(true)}
            >
              {t('actions.edit')}
            </Button>
            <ConfirmAction
              trigger={(open) => (
                <Button type="button" size="sm" variant="ghost" onClick={open}>
                  {t('actions.remove')}
                </Button>
              )}
              title={t('remove.title')}
              description={t('remove.description')}
              consequences={[
                t('remove.consequences.replicas'),
                t('remove.consequences.manual'),
                t('remove.consequences.history'),
              ]}
              confirmLabel={t('remove.confirm')}
              pendingLabel={t('remove.pending')}
              pending={clear.isPending}
              error={clear.error?.message ?? null}
              onOpenChange={() => clear.reset()}
              onConfirm={(close) =>
                clear.mutate(undefined, {
                  onSuccess: () => {
                    close()
                    toast.add({ title: t('toast.removed'), type: 'success' })
                  },
                })
              }
            />
          </div>
        </div>
        <p className="text-sm text-muted-foreground">
          {policy.condition.message}
        </p>
        {step ? (
          <Alert role="status">
            <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
              <span>{t(`next.${step}`)}</span>
              <NextStepAction
                appName={appName}
                step={step}
                policy={policy}
                pending={save.isPending}
                onRaise={(fields) =>
                  save.mutate(fields, {
                    onSuccess: () => {
                      toast.add({ title: t('toast.saved'), type: 'success' })
                    },
                    onError: (err) => {
                      toast.add({ title: err.message, type: 'error' })
                    },
                  })
                }
              />
            </AlertDescription>
          </Alert>
        ) : null}
        <Summary policy={policy} />
        <AutoscaleHistory appName={appName} onEdit={() => setEditing(true)} />
      </div>
    )
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <CardTitle>{t('title')}</CardTitle>
          <InfoTip>{t('description')}</InfoTip>
        </div>
      </CardHeader>
      <CardContent>{body}</CardContent>
    </Card>
  )
}
