import { lazy, Suspense, useMemo, useState, type ComponentProps } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT, type UntypedT } from '@/i18n/untypedNamespaceT'
import { BellRingGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { AlertTemplatePicker } from './AlertTemplatePicker'
import { CopyAlertRulesDialog } from './CopyAlertRulesDialog'
import { EditAlertRuleDialog } from './EditAlertRuleDialog'
import { LogRuleCondition } from './LogRuleCondition'
import { EditLogRuleDialog } from './EditLogRuleDialog'
import { DeleteAlertRuleDialog } from './DeleteAlertRuleDialog'
import { RuleNoiseDialog } from './RuleNoiseDialog'
import { RecentChanges } from './RecentChanges'
import { Button } from '@/components/ui/button'

// The create form (presets, preview chart, every rule kind) loads on its own so the
// alerts page stays light; the trigger shows at once while it streams in.
const CreateAlertRuleDialogLazy = lazy(() =>
  import('./CreateAlertRuleDialog').then((m) => ({
    default: m.CreateAlertRuleDialog,
  })),
)

function CreateAlertRuleDialog(
  props: ComponentProps<typeof CreateAlertRuleDialogLazy>,
) {
  const { t: tp } = useTranslation('panelCopy')
  return (
    <Suspense
      fallback={
        <Button size="sm" disabled>
          {tp('more.createRule')}
        </Button>
      }
    >
      <CreateAlertRuleDialogLazy {...props} />
    </Suspense>
  )
}
import { SilenceRuleMenu } from './SilenceRuleMenu'
import { SendTestRuleButton } from './SendTestRuleButton'
import { AppSloCard } from './AppSloCard'
import { SloSuggestion } from './SloSuggestion'
import {
  STATE_BADGE_VARIANT,
  formatCondition,
  formatDate,
  formatLastValue,
  maskNotifyUrl,
  ruleState,
  type RuleState,
} from './alertRulesFormat'
import { StateDot } from './AlertStateDot'
import { useAlertRules } from '../queries/alerts'
import { useAlertHistory } from '../queries/alertNoise'
import { useAlertRoutePreview } from '../queries/alertRoutes'
import { RuleSilenceEnd } from './RuleFiringExtras'
import { lastFiredByRule } from './ruleFiring'
import { alertRuleToFormValues } from '../lib/alertRuleForm'
import type { AlertRule, CreateAlertRuleRequest } from '../types/alerts'
import type { AppVolume } from '../types/appDetail'
import { ClipReveal } from '@/components/ui/ClipReveal'

// How many recent firings "Last fired" looks back over; older ones show a dash.
const HISTORY_LIMIT = 100

// Alert rules for the app detail page. A firing crashloop rule links to the
// app's own log view: the API has no endpoint returning the log lines that
// were attached to the outbound notification event.

function NotifyChannelCell({ rule }: { rule: AlertRule }) {
  const { t } = useTranslation('alertSetup')
  if (!rule.notify_url) {
    return (
      <span className="text-muted-foreground">{t('rules.notConfigured')}</span>
    )
  }
  return (
    <div className="flex flex-col gap-0.5">
      <Badge variant="outline">{rule.notify_kind ?? t('rules.generic')}</Badge>
      <span className="max-w-[16rem] truncate font-mono text-xs text-muted-foreground">
        <ClipReveal text={rule.notify_url} />
        {maskNotifyUrl(rule.notify_url)}
      </span>
    </div>
  )
}

// A catch-all alert route can deliver a rule with no channel, so ask before flagging it.
function NoChannelNotice({
  appName,
  rule,
  volumes,
}: {
  appName: string
  rule: AlertRule
  volumes?: AppVolume[]
}) {
  const { t } = useTranslation('alertSetup')
  const preview = useAlertRoutePreview(
    rule.enabled && !rule.notify_url
      ? {
          app: appName,
          kind: rule.kind,
          severity: rule.severity,
          rule_channel_id: rule.channel_id,
        }
      : null,
  )
  if (preview.data?.inbox_only !== true) return null
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Badge variant="warning">{t('rules.noChannel')}</Badge>
      {rule.log_rule ? null : (
        <EditAlertRuleDialog
          appName={appName}
          rule={rule}
          volumes={volumes}
          triggerLabel={t('rules.addChannel')}
        />
      )}
    </span>
  )
}

const STATE_KEYS = {
  firing: 'rules.stateFiring',
  pending: 'rules.statePending',
  ok: 'rules.stateOk',
} as const satisfies Record<RuleState, string>

const COUNT_KEYS = {
  firing: 'rules.countFiring',
  pending: 'rules.countPending',
  ok: 'rules.countOk',
} as const satisfies Record<RuleState, string>

function buildColumns(
  appName: string,
  t: UntypedT,
  lastFired: Map<string, string>,
  volumes: AppVolume[] | undefined,
): ResponsiveColumn<AlertRule>[] {
  return [
    {
      id: 'name',
      header: t('rules.colName'),
      primary: true,
      cell: (rule) => (
        <span className="flex flex-col items-start gap-1 font-medium md:min-w-44 text-foreground">
          {rule.name}
          <NoChannelNotice appName={appName} rule={rule} volumes={volumes} />
          {!rule.enabled ? (
            <Badge variant="muted">
              {rule.labels?.disabled_reason
                ? t('rules.autoDisabled')
                : t('rules.disabled')}
            </Badge>
          ) : null}
          {!rule.enabled && rule.labels?.disabled_reason ? (
            <span className="block text-xs font-normal text-muted-foreground">
              {rule.labels.disabled_reason}
            </span>
          ) : null}
        </span>
      ),
    },
    {
      id: 'state',
      header: t('rules.colState'),
      cell: (rule) => {
        const state: RuleState = ruleState(rule)
        // A rule that is off is not evaluated, so it must not read as healthy.
        if (!rule.enabled) {
          return <span className="text-muted-foreground">-</span>
        }
        return (
          <div className="flex flex-col items-start gap-1">
            <Badge variant={STATE_BADGE_VARIANT[state]}>
              <StateDot state={state} />
              {t(STATE_KEYS[state])}
            </Badge>
            {rule.silenced ? (
              <Badge variant="muted" title={t('rules.silencedTip')}>
                {t('rules.silenced')}
              </Badge>
            ) : null}
            {rule.silenced && rule.silenced_by ? (
              <RuleSilenceEnd
                ruleId={rule.id}
                ruleName={rule.name}
                silenceId={rule.silenced_by}
              />
            ) : null}
            {(rule.kind === 'crashloop' || rule.kind === 'oom_killed') &&
            state === 'firing' ? (
              <Link
                to="/apps/$name/logs"
                params={{ name: appName }}
                className="text-xs text-primary underline underline-offset-2"
              >
                {t('rules.viewLogs')}
              </Link>
            ) : null}
          </div>
        )
      },
    },
    {
      id: 'kind',
      header: t('rules.colKind'),
      priority: 2,
      cell: (rule) => (
        <Badge
          variant={
            rule.kind === 'crashloop' || rule.kind === 'oom_killed'
              ? 'destructive'
              : 'outline'
          }
        >
          {rule.kind}
        </Badge>
      ),
    },
    {
      id: 'condition',
      header: t('rules.colCondition'),
      priority: 2,
      cell: (rule) => (
        <span className="block font-mono text-xs break-words text-muted-foreground">
          {rule.log_rule ? (
            <LogRuleCondition rule={rule} />
          ) : (
            formatCondition(rule)
          )}
        </span>
      ),
    },
    {
      id: 'lastEvaluated',
      header: t('rules.colLastEvaluated'),
      priority: 3,
      cell: (rule) => (
        <span className="text-muted-foreground">
          {formatDate(rule.last_evaluated_at, t('rules.never'))}
        </span>
      ),
    },
    {
      id: 'lastFired',
      header: t('rules.colLastFired'),
      priority: 2,
      cell: (rule) => (
        <span className="text-muted-foreground">
          {formatDate(lastFired.get(rule.id), '-')}
        </span>
      ),
    },
    {
      id: 'lastValue',
      header: t('rules.colLastValue'),
      priority: 3,
      cell: (rule) => (
        <span className="text-muted-foreground">{formatLastValue(rule)}</span>
      ),
    },
    {
      id: 'notify',
      header: t('rules.colNotify'),
      priority: 3,
      cell: (rule) => <NotifyChannelCell rule={rule} />,
    },
  ]
}

// Small "N firing / N pending / N ok" chips above the table, so a rule's
// state is scannable at a glance without reading every row, the same
// summary-before-detail shape alerting UIs (Grafana's alert list,
// PagerDuty) use.
function StateSummary({ rules }: { rules: AlertRule[] }) {
  const { t } = useTranslation('alertSetup')
  const counts = useMemo(() => {
    const result: Record<RuleState, number> = { firing: 0, pending: 0, ok: 0 }
    for (const rule of rules.filter((r) => r.enabled)) {
      result[ruleState(rule)] += 1
    }
    return result
  }, [rules])

  return (
    <div className="flex items-center gap-3 text-xs text-muted-foreground">
      {(Object.keys(STATE_KEYS) as RuleState[]).map((state) =>
        counts[state] > 0 ? (
          <span key={state} className="flex items-center gap-1.5">
            <StateDot state={state} />
            {t(COUNT_KEYS[state], { count: counts[state] })}
          </span>
        ) : null,
      )}
    </div>
  )
}

// Settings the create form has no input for. The legacy raw webhook is left out: it is a secret.
function uneditedSettings(rule: AlertRule): Partial<CreateAlertRuleRequest> {
  const labels = { ...rule.labels }
  delete labels.disabled_reason
  return {
    severity: rule.severity,
    labels,
    consecutive_failures: rule.consecutive_failures,
    flap_threshold: rule.flap_threshold,
    flap_window: rule.flap_window,
    escalate_channel_id: rule.escalate_channel_id,
    escalate_after: rule.escalate_after,
    runbook: rule.runbook,
    action: rule.action,
  }
}

export function AlertRulesPanel({
  appName,
  volumes,
}: {
  appName: string
  volumes?: AppVolume[]
}) {
  const { t } = useTranslation('common')
  const ta = useUntypedNamespaceT('alertSetup')
  const { data, isLoading, error } = useAlertRules(appName)
  const rules = data ?? []
  const [duplicating, setDuplicating] = useState<AlertRule | null>(null)
  const history = useAlertHistory({
    app: appName,
    event: 'fired',
    limit: HISTORY_LIMIT,
  })
  const columns = useMemo(
    () =>
      buildColumns(appName, ta, lastFiredByRule(history.data ?? []), volumes),
    [appName, ta, history.data, volumes],
  )
  const anyFiring = rules.some((r) => ruleState(r) === 'firing')

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
            <BellRingGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {ta('rules.title')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            {ta('rules.description')}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {rules.length > 0 ? <StateSummary rules={rules} /> : null}
          {rules.length > 0 ? <AlertTemplatePicker appName={appName} /> : null}
          {rules.length > 0 ? <CopyAlertRulesDialog appName={appName} /> : null}
          <CreateAlertRuleDialog appName={appName} volumes={volumes} />
        </div>
      </div>

      <AppSloCard appName={appName} rules={rules} />
      <SloSuggestion appName={appName} rules={rules} />

      <div className="mt-3 space-y-3">
        {isLoading ? (
          <TableSkeleton columnCount={8} rowCount={3} />
        ) : error ? (
          <p className="text-sm text-destructive">{error.message}</p>
        ) : rules.length === 0 ? (
          <EmptyState
            icon={<BellRingGlassIcon className="size-6" />}
            title={ta('rules.emptyTitle')}
            description={ta('rules.emptyDescription')}
            action={
              <div className="flex flex-wrap items-center justify-center gap-2">
                <AlertTemplatePicker appName={appName} />
                <CreateAlertRuleDialog appName={appName} volumes={volumes} />
              </div>
            }
          />
        ) : (
          <>
            <ResponsiveTable
              rows={rules}
              columns={columns}
              getRowId={(rule) => rule.id}
              ariaLabel={t('tableLabels.alertRules')}
              renderActions={(rule) => (
                <span className="flex flex-wrap justify-end gap-2 max-md:max-w-36">
                  <SendTestRuleButton
                    appName={appName}
                    ruleId={rule.id}
                    ruleName={rule.name}
                  />
                  <SilenceRuleMenu
                    appName={appName}
                    ruleId={rule.id}
                    ruleName={rule.name}
                  />
                  <RuleNoiseDialog appName={appName} rule={rule} />
                  {rule.log_rule ? null : (
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label={ta('rules.duplicateAria', {
                        name: rule.name,
                      })}
                      onClick={() => setDuplicating(rule)}
                    >
                      <CopyGlassIcon className="size-4" aria-hidden="true" />
                      {ta('rules.duplicate')}
                    </Button>
                  )}
                  {rule.log_rule ? (
                    <EditLogRuleDialog appName={appName} rule={rule} />
                  ) : (
                    <EditAlertRuleDialog
                      appName={appName}
                      rule={rule}
                      volumes={volumes}
                    />
                  )}
                  <DeleteAlertRuleDialog appName={appName} rule={rule} />
                </span>
              )}
            />
            {anyFiring ? (
              <div className="rounded-lg border border-border bg-muted/30 p-3">
                <RecentChanges app={appName} />
              </div>
            ) : null}
          </>
        )}
      </div>

      {duplicating ? (
        <Suspense fallback={null}>
          <CreateAlertRuleDialogLazy
            key={duplicating.id}
            appName={appName}
            volumes={volumes}
            prefill={{
              ...alertRuleToFormValues(duplicating),
              name: ta('rules.duplicateName', { name: duplicating.name }),
              enabled: duplicating.own_enabled ?? duplicating.enabled,
            }}
            extra={uneditedSettings(duplicating)}
            notice={
              duplicating.notify_url && !duplicating.channel_id
                ? ta('rules.duplicateWebhookLost')
                : undefined
            }
            onClose={() => setDuplicating(null)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}
