// spec: 203d9f11dd8a

import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import {
  Controller,
  useForm,
  type Control,
  type FieldErrors,
} from 'react-hook-form'
import { CirclePlusGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import {
  ALERT_PRESETS,
  CUSTOM_PRESET_ID,
  matchAlertPreset,
  type AlertPreset,
} from '@/lib/alertRulePresets'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { DurationInput } from '@/components/ui/duration-input'
import { toast } from '@/components/ui/toast'
import { useCreateAlertRule } from '../queries/alerts'
import { useNotificationChannelsOptional } from '../queries/notificationChannels'
import { useScheduledTasks } from '../queries/scheduledTasks'
import { useDatabases } from '../queries/databases'
import { useMonitors } from '../queries/monitors'
import { DatabaseRuleFields } from './DatabaseRuleFields'
import {
  TrafficRuleFields,
  type TrafficRuleFormShape,
} from './TrafficRuleFields'
import {
  PARKED_CERT_DEFAULT_DAYS,
  PARKED_CERT_KIND,
  TRAFFIC_DROP_DEFAULTS,
  TRAFFIC_DROP_KIND,
  isTrafficKind,
} from '@/lib/alertTrafficKinds'
import {
  isDatabaseRuleKind,
  type DatabaseRuleFormShape,
} from '@/lib/databaseRuleKinds'
import { AlertKindGuidance } from './AlertKindGuidance'
import { alertKindLabel, isAlertKindCopyKind } from './alertKindCopy'
import { CHANNEL_KIND_LABEL } from './notificationChannelKind'
import { METRIC_NAME_LABEL, METRIC_NAME_OPTIONS } from './metricName'
import {
  BackupMissingFields,
  type BackupMissingFormShape,
} from './BackupMissingFields'
import type {} from '../types/alerts'
import { isScheduledTaskKind } from '../types/alerts'
import { AlertPreviewChart } from './AlertPreviewChart'
import { SloRuleFields, type SloFormShape } from './SloRuleFields'
import {
  ALERT_COMPARATOR_OPTIONS,
  ALERT_KIND_OPTIONS,
  alertRuleFormSchema,
  buildAlertRuleRequest,
  ALERT_RULE_DEFAULT_VALUES,
  type AlertRuleFormInput,
  type AlertRuleFormOutput,
} from '@/lib/alertRuleForm'
import type { AppVolume } from '../types/appDetail'
import { labelOf } from '@/lib/labelOf'

// DEFAULT_PATCH_STATUS_THRESHOLD mirrors
// internal/alerting.DefaultPatchStatusThreshold: display-only copy for
// the patch_status description below, since a patch_status rule has no
// per-rule threshold field to show instead (the real, enforced value
// lives engine-wide, set by APP_ALERT_PATCH_STATUS_THRESHOLD).
const DEFAULT_PATCH_STATUS_THRESHOLD = 1

// DEFAULT_NODE_CPU_THRESHOLD_PERCENT/DEFAULT_NODE_MEMORY_THRESHOLD_GIB
// mirror internal/alerting.DefaultNodeCPUThresholdPercent/
// DefaultNodeMemoryThresholdBytes for the node_resource_usage
// description below (the real, enforced values live engine-wide, set by
// APP_ALERT_NODE_CPU_THRESHOLD_PERCENT/
// APP_ALERT_NODE_MEMORY_THRESHOLD_BYTES). Memory is shown in GiB, not
// raw bytes, purely for readability here; the env var itself is bytes.
const DEFAULT_NODE_CPU_THRESHOLD_PERCENT = 80
const DEFAULT_NODE_MEMORY_THRESHOLD_GIB = 4

// Create-via-dialog flow for a new alert rule, following
// CreateTokenDialog's shape: a trigger button, a form inside
// DialogContent, mutate on submit, close on success. Unlike
// CreateTokenDialog there is no one-time-secret reveal step here, POST
// /api/v1/apps/{name}/alerts's response has nothing sensitive in it, so
// the dialog just closes on success rather than swapping to a second
// view.
export function CreateAlertRuleDialog({
  appName,
  volumes,
  prefill,
  onClose,
}: {
  appName: string
  volumes?: AppVolume[]
  /** Opens the dialog at once with these values, e.g. from a query result. */
  prefill?: Partial<AlertRuleFormInput>
  onClose?: () => void
}) {
  const [open, setOpen] = useState(prefill !== undefined)
  const createRule = useCreateAlertRule(appName)
  const channelsQuery = useNotificationChannelsOptional()
  const channels = channelsQuery.data ?? []
  const { t } = useTranslation('observability')
  const { t: tAlert } = useTranslation('alertSetup')
  const { t: tRegression } = useTranslation('alertRegression')
  const scheduledTasksQuery = useScheduledTasks(appName)
  const scheduledTasks = scheduledTasksQuery.data ?? []
  const databasesQuery = useDatabases()
  // null data means the monitors API is off, so the kind is not offered.
  const monitorsEnabled = Boolean(useMonitors().data)
  const databases = databasesQuery.data ?? []
  const {
    control,
    register,
    handleSubmit,
    formState,
    reset,
    watch,
    setValue,
    getValues,
  } = useForm<AlertRuleFormInput, unknown, AlertRuleFormOutput>({
    resolver: zodResolver(alertRuleFormSchema),
    defaultValues: { ...ALERT_RULE_DEFAULT_VALUES, ...prefill },
  })
  const tPreset = useUntypedNamespaceT('alertSetup')
  // A prefilled dialog can be reopened with new values: seed the form again each time.
  const prefillRef = useRef(prefill)
  prefillRef.current = prefill
  useEffect(() => {
    if (open && prefillRef.current)
      reset({ ...ALERT_RULE_DEFAULT_VALUES, ...prefillRef.current })
  }, [open, reset])
  // Opening the dialog picks a preset and collapses this; Custom opens it again.
  const [advancedOpen, setAdvancedOpen] = useState(true)
  const kind = watch('kind')
  const presetFields = watch([
    'kind',
    'metric',
    'comparator',
    'threshold',
    'forDuration',
    'restartCountThreshold',
    'restartWindow',
  ])
  const previewMetric = watch('metric')
  const previewComparator = watch('comparator')
  const previewThreshold = watch('threshold')
  const selectedChannelId = watch('channelId')
  const backupResourceKind = watch('backupResourceKind')
  const sloObjective = watch('sloObjective')
  const sloTarget = watch('sloTarget')
  const sloLatencyMs = watch('sloLatencyMs')

  const previewChart = (
    <AlertPreviewChart
      appName={appName}
      metric={previewMetric}
      comparator={previewComparator}
      threshold={previewThreshold as string | number | undefined}
    />
  )

  const selectedPreset = matchAlertPreset({
    kind: presetFields[0],
    metric: presetFields[1],
    comparator: presetFields[2],
    threshold: presetFields[3],
    forDuration: presetFields[4],
    restartCountThreshold: presetFields[5],
    restartWindow: presetFields[6],
  })
  const presetCards: PresetCard[] = [
    ...ALERT_PRESETS.map((preset) => ({
      id: preset.id,
      label: tPreset(`presets.items.${preset.id}.label`),
      caption: tPreset(`presets.items.${preset.id}.caption`),
    })),
    {
      id: CUSTOM_PRESET_ID,
      label: tPreset('presets.custom'),
      caption: tPreset('presets.customCaption'),
    },
  ]

  const presetName = (id: string) => id.replace(/_/g, '-')

  function applyPreset(id: string) {
    if (id === CUSTOM_PRESET_ID) {
      // Custom is a blank slate: preset-owned fields go back to the form defaults.
      const d = ALERT_RULE_DEFAULT_VALUES
      setValue('kind', d.kind)
      setValue('metric', d.metric)
      setValue('comparator', d.comparator)
      setValue('threshold', d.threshold)
      setValue('forDuration', d.forDuration)
      setValue('restartCountThreshold', d.restartCountThreshold)
      setValue('restartWindow', d.restartWindow)
      if (ALERT_PRESETS.some((p) => presetName(p.id) === getValues('name')))
        setValue('name', '')
      setAdvancedOpen(true)
      return
    }
    const preset: AlertPreset | undefined = ALERT_PRESETS.find(
      (p) => p.id === id,
    )
    if (!preset) return
    const v = preset.values
    if (v.kind !== undefined) setValue('kind', v.kind)
    if (v.metric !== undefined) setValue('metric', v.metric)
    if (v.comparator !== undefined) setValue('comparator', v.comparator)
    if (v.threshold !== undefined) setValue('threshold', v.threshold)
    if (v.forDuration !== undefined) setValue('forDuration', v.forDuration)
    if (v.restartCountThreshold !== undefined)
      setValue('restartCountThreshold', v.restartCountThreshold)
    if (v.restartWindow !== undefined)
      setValue('restartWindow', v.restartWindow)
    // Keep a name the user typed; replace an empty one or a previous preset's.
    const name = getValues('name')
    if (name === '' || ALERT_PRESETS.some((p) => presetName(p.id) === name))
      setValue('name', presetName(preset.id))
    setAdvancedOpen(false)
  }

  function handleOpenChange(next: boolean) {
    setOpen(next)
    // Recommend first: a new rule starts on the crash loop preset.
    if (next) applyPreset('crashloop')
    if (!next) {
      onClose?.()
      reset(ALERT_RULE_DEFAULT_VALUES)
      setAdvancedOpen(true)
      createRule.reset()
    }
  }

  const onSubmit = handleSubmit(
    (values) => {
      const req = buildAlertRuleRequest(values, appName)
      createRule.mutate(req, {
        onSuccess: () => {
          handleOpenChange(false)
          toast.add({
            title: `Alert rule "${req.name}" created.`,
            type: 'success',
          })
        },
      })
    },
    () => {
      setAdvancedOpen(true)
    },
  )

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        prefill ? null : (
          <DialogTrigger render={<Button size="sm" />}>
            Create rule
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5">
            <CirclePlusGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            Create alert rule
          </DialogTitle>
          <DialogDescription>
            {tPreset('presets.description')}
          </DialogDescription>
        </ModalHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          {/* A rule opened from a query leads with the chart it came from. */}
          {prefill && kind === 'threshold' ? previewChart : null}
          <RecommendFirstShell
            bare
            label={tPreset('presets.label')}
            advancedOpen={advancedOpen}
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tPreset('presets.advanced')}
            onSubmit={() => undefined}
            recommended={
              <>
                <PresetCards
                  ariaLabel={tPreset('presets.label')}
                  className="grid-cols-2 sm:grid-cols-3 lg:grid-cols-3"
                  value={selectedPreset}
                  onChange={applyPreset}
                  cards={presetCards}
                />
                <Field>
                  <FieldLabel htmlFor="rule-name">Name</FieldLabel>
                  <Input
                    id="rule-name"
                    placeholder="e.g. high-cpu"
                    {...register('name')}
                  />
                  <FieldError errors={[formState.errors.name]} />
                </Field>

                <Field>
                  <FieldLabel htmlFor="rule-channel">
                    Notify channel (optional)
                  </FieldLabel>
                  {channels.length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      No channels connected yet. Connect one from Settings
                      &rarr; Notification channels first.
                    </p>
                  ) : (
                    <>
                      <Controller
                        control={control}
                        name="channelId"
                        render={({ field }) => (
                          <Select
                            value={field.value}
                            onValueChange={field.onChange}
                          >
                            <SelectTrigger id="rule-channel" className="w-full">
                              <SelectValue placeholder="Choose a connected channel" />
                            </SelectTrigger>
                            <SelectContent>
                              {channels.map((channel) => (
                                <SelectItem key={channel.id} value={channel.id}>
                                  {channel.name} (
                                  {labelOf(CHANNEL_KIND_LABEL, channel.kind)})
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        )}
                      />
                      <FieldDescription>
                        Reuses a channel connection from Settings &rarr;
                        Notification channels; leave unset to create the rule
                        without a notify destination.
                      </FieldDescription>
                    </>
                  )}
                  {!selectedChannelId ? (
                    <p
                      role="status"
                      className="text-sm text-amber-700 dark:text-amber-400"
                    >
                      {t('alerts.noChannelWarning')}
                    </p>
                  ) : null}
                </Field>

                <Field orientation="horizontal">
                  <Controller
                    control={control}
                    name="enabled"
                    render={({ field }) => (
                      <Switch
                        id="rule-enabled"
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    )}
                  />
                  <FieldLabel htmlFor="rule-enabled">Enabled</FieldLabel>
                </Field>
              </>
            }
            advanced={
              <div className="space-y-4">
                <Field>
                  <FieldLabel htmlFor="rule-kind">Kind</FieldLabel>
                  <Controller
                    control={control}
                    name="kind"
                    render={({ field }) => (
                      <Select
                        value={field.value}
                        onValueChange={(next) => {
                          field.onChange(next)
                          if (next === 'control_plane_backup_stale') {
                            setValue('forDuration', '72h')
                          }
                          if (next === TRAFFIC_DROP_KIND) {
                            setValue(
                              'forDuration',
                              TRAFFIC_DROP_DEFAULTS.window,
                            )
                            setValue('threshold', TRAFFIC_DROP_DEFAULTS.percent)
                            setValue(
                              'restartCountThreshold',
                              TRAFFIC_DROP_DEFAULTS.minRequests,
                            )
                          }
                          if (next === PARKED_CERT_KIND)
                            setValue('threshold', PARKED_CERT_DEFAULT_DAYS)
                          if (next === 'database_disk_high')
                            setValue('threshold', 85)
                          if (next === 'database_connections_high')
                            setValue('threshold', 80)
                          if (next === 'database_backup_stale')
                            setValue('threshold', 26)
                        }}
                      >
                        <SelectTrigger id="rule-kind" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {ALERT_KIND_OPTIONS.filter(
                            (option) =>
                              !option.value.startsWith('monitor_') ||
                              monitorsEnabled ||
                              kind === option.value,
                          ).map((option) => (
                            <SelectItem key={option.value} value={option.value}>
                              <option.Icon
                                className="size-4.5 text-muted-foreground"
                                aria-hidden="true"
                              />
                              {isTrafficKind(option.value)
                                ? option.value === 'domain_traffic_drop'
                                  ? tAlert(
                                      'trafficKinds.kind.domain_traffic_drop.label',
                                    )
                                  : option.value ===
                                      'domain_registration_expiry'
                                    ? tAlert(
                                        'trafficKinds.kind.domain_registration_expiry.label',
                                      )
                                    : tAlert(
                                        'trafficKinds.kind.parked_domain_cert_expiry.label',
                                      )
                                : isAlertKindCopyKind(option.value)
                                  ? alertKindLabel(t, option.value)
                                  : option.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    )}
                  />
                </Field>

                {isTrafficKind(kind) ? (
                  <TrafficRuleFields
                    idPrefix="rule"
                    kind={kind}
                    appName={appName}
                    control={
                      control as unknown as Control<TrafficRuleFormShape>
                    }
                    errors={
                      formState.errors as unknown as FieldErrors<TrafficRuleFormShape>
                    }
                    register={register}
                  />
                ) : kind === 'cert_expiry' ? (
                  <p className="text-sm text-muted-foreground">
                    Watches every certificate on the whole control plane, not
                    just this app&apos;s own domains, and fires as soon as any
                    of them is expiring soon or already expired.
                  </p>
                ) : kind === 'patch_status' ? (
                  <p className="text-sm text-muted-foreground">
                    Watches every node on the whole control plane, not just the
                    ones this app happens to run on, and fires as soon as any
                    node has at least {DEFAULT_PATCH_STATUS_THRESHOLD} pending
                    OS security patch (the control plane&apos;s configured
                    threshold, overridable via
                    APP_ALERT_PATCH_STATUS_THRESHOLD).
                  </p>
                ) : kind === 'node_disk_space' ? (
                  <AlertKindGuidance kind="node_disk_space" />
                ) : kind === 'node_cert_expiring' ? (
                  <p className="text-sm text-muted-foreground">
                    Watches every node&apos;s agent certificate and fires when
                    one is inside the control plane&apos;s warning window
                    (APP_NODE_CERT_EXPIRY_WARNING, 21 days by default) or
                    already expired. Healthy agents renew well before that, so
                    this means renewal is failing or the node needs
                    re-enrolling.
                  </p>
                ) : kind === 'node_offline' ? (
                  <p className="text-sm text-muted-foreground">
                    Watches every node on the whole control plane and fires as
                    soon as any node is marked offline (its agent stopped
                    heartbeating). It resolves when every node is back online.
                  </p>
                ) : kind === 'node_resource_usage' ? (
                  <p className="text-sm text-muted-foreground">
                    Watches every node&apos;s summed CPU and memory usage across
                    its placed containers, on the whole control plane, and fires
                    as soon as either crosses its threshold: CPU at{' '}
                    {DEFAULT_NODE_CPU_THRESHOLD_PERCENT}% (overridable via
                    APP_ALERT_NODE_CPU_THRESHOLD_PERCENT), memory at{' '}
                    {DEFAULT_NODE_MEMORY_THRESHOLD_GIB} GiB (overridable via
                    APP_ALERT_NODE_MEMORY_THRESHOLD_BYTES). Memory has no honest
                    node-capacity percentage to compare against today, so unlike
                    CPU it&apos;s an absolute floor, not a proportion.
                  </p>
                ) : kind === 'control_plane_backup_stale' ||
                  kind === 'log_archive_stale' ? (
                  <>
                    <p className="text-sm text-muted-foreground">
                      {kind === 'log_archive_stale'
                        ? 'Watches every log archive policy and fires when one fails or has not shipped logs successfully within its age limit.'
                        : 'Watches the newest control plane self-backup snapshot and fires when it gets too old. Stays quiet when scheduled control plane backups are disabled (APP_CONTROL_PLANE_BACKUP_INTERVAL=0).'}
                    </p>
                    <Field>
                      <FieldLabel htmlFor="rule-cp-backup-max-age">
                        Maximum age (optional)
                      </FieldLabel>
                      <Controller
                        control={control}
                        name="forDuration"
                        render={({ field }) => (
                          <DurationInput
                            id="rule-cp-backup-max-age"
                            value={field.value}
                            onChange={field.onChange}
                            onBlur={field.onBlur}
                          />
                        )}
                      />
                      <FieldDescription>
                        {kind === 'log_archive_stale'
                          ? 'Fire once a policy has gone this long without a successful archive. Leave blank for three intervals (at least 2 hours).'
                          : 'Fire once the newest snapshot is older than this. Leave blank for 3 days.'}
                      </FieldDescription>
                      <FieldError errors={[formState.errors.forDuration]} />
                    </Field>
                  </>
                ) : kind === 'domain_health' ? (
                  <>
                    <p className="text-sm text-muted-foreground">
                      Watches every domain currently configured on this app
                      (unlike cert_expiry above, scoped to this app&apos;s own
                      domains, not the whole control plane) and fires if any of
                      them stops resolving to this control plane or starts
                      pointing elsewhere, e.g. a CNAME silently repointed away.
                    </p>
                    <Field>
                      <FieldLabel htmlFor="rule-domain-health-for-duration">
                        For duration (optional)
                      </FieldLabel>
                      <Controller
                        control={control}
                        name="forDuration"
                        render={({ field }) => (
                          <DurationInput
                            id="rule-domain-health-for-duration"
                            value={field.value}
                            onChange={field.onChange}
                            onBlur={field.onBlur}
                          />
                        )}
                      />
                      <FieldDescription>
                        Require a bad DNS check to persist this long before
                        firing, so one transient lookup blip doesn&apos;t page
                        anyone. Leave blank to fire on the first bad check.
                      </FieldDescription>
                      <FieldError errors={[formState.errors.forDuration]} />
                    </Field>
                  </>
                ) : kind === 'slo_burn' ? (
                  <SloRuleFields
                    idPrefix="rule"
                    app={appName}
                    control={control as unknown as Control<SloFormShape>}
                    errors={formState.errors as FieldErrors<SloFormShape>}
                    objective={sloObjective}
                    target={sloTarget as string | number}
                    latencyMs={sloLatencyMs as string | number}
                  />
                ) : kind === 'threshold' ? (
                  <>
                    <Field>
                      <FieldLabel htmlFor="rule-metric">Metric</FieldLabel>
                      <Controller
                        control={control}
                        name="metric"
                        render={({ field }) => (
                          <Select
                            value={field.value}
                            onValueChange={field.onChange}
                          >
                            <SelectTrigger id="rule-metric" className="w-full">
                              <SelectValue placeholder="Choose a metric" />
                            </SelectTrigger>
                            <SelectContent>
                              {METRIC_NAME_OPTIONS.map((option) => (
                                <SelectItem key={option} value={option}>
                                  {METRIC_NAME_LABEL[option]}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        )}
                      />
                      <FieldError errors={[formState.errors.metric]} />
                    </Field>

                    <div className="flex gap-2">
                      <Field className="w-40 shrink-0">
                        <FieldLabel htmlFor="rule-comparator">
                          Comparator
                        </FieldLabel>
                        <Controller
                          control={control}
                          name="comparator"
                          render={({ field }) => (
                            <Select
                              value={field.value}
                              onValueChange={field.onChange}
                            >
                              <SelectTrigger
                                id="rule-comparator"
                                className="w-full"
                              >
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {ALERT_COMPARATOR_OPTIONS.map((option) => (
                                  <SelectItem
                                    key={option.value}
                                    value={option.value}
                                  >
                                    {option.label}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          )}
                        />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="rule-threshold">
                          Threshold
                        </FieldLabel>
                        <Input
                          id="rule-threshold"
                          type="number"
                          step="any"
                          {...register('threshold')}
                        />
                        <FieldError errors={[formState.errors.threshold]} />
                      </Field>
                    </div>

                    {prefill ? null : previewChart}

                    <Field>
                      <FieldLabel htmlFor="rule-for-duration">
                        For duration (optional)
                      </FieldLabel>
                      <Controller
                        control={control}
                        name="forDuration"
                        render={({ field }) => (
                          <DurationInput
                            id="rule-for-duration"
                            value={field.value}
                            onChange={field.onChange}
                            onBlur={field.onBlur}
                          />
                        )}
                      />
                      <FieldError errors={[formState.errors.forDuration]} />
                    </Field>
                  </>
                ) : isScheduledTaskKind(kind) ? (
                  <>
                    <Field>
                      <FieldLabel htmlFor="rule-scheduled-task">
                        Scheduled task
                      </FieldLabel>
                      {scheduledTasks.length === 0 ? (
                        <p className="text-sm text-muted-foreground">
                          This app has no scheduled tasks yet. Create one from
                          the Jobs section first.
                        </p>
                      ) : (
                        <Controller
                          control={control}
                          name="scheduledTaskId"
                          render={({ field }) => (
                            <Select
                              value={field.value}
                              onValueChange={field.onChange}
                            >
                              <SelectTrigger
                                id="rule-scheduled-task"
                                className="w-full"
                              >
                                <SelectValue placeholder="Choose a scheduled task" />
                              </SelectTrigger>
                              <SelectContent>
                                {scheduledTasks.map((task) => (
                                  <SelectItem key={task.id} value={task.id}>
                                    {task.name || task.command.join(' ')}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          )}
                        />
                      )}
                      <FieldError errors={[formState.errors.scheduledTaskId]} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="rule-scheduled-task-failures">
                        Consecutive failures threshold
                      </FieldLabel>
                      <Input
                        id="rule-scheduled-task-failures"
                        type="number"
                        step="1"
                        min="1"
                        {...register('restartCountThreshold')}
                      />
                      <FieldError
                        errors={[formState.errors.restartCountThreshold]}
                      />
                    </Field>
                  </>
                ) : isDatabaseRuleKind(kind) ? (
                  <DatabaseRuleFields
                    idPrefix="rule"
                    kind={kind}
                    control={
                      control as unknown as Control<DatabaseRuleFormShape>
                    }
                    errors={
                      formState.errors as unknown as FieldErrors<DatabaseRuleFormShape>
                    }
                    register={register}
                    databases={databases}
                  />
                ) : kind === 'backup_missing' ? (
                  <BackupMissingFields
                    idPrefix="rule"
                    control={
                      control as unknown as Control<BackupMissingFormShape>
                    }
                    errors={formState.errors}
                    backupResourceKind={backupResourceKind}
                    databases={databases}
                    volumes={volumes}
                  />
                ) : kind === 'email_delivery_failing' ? (
                  <AlertKindGuidance kind="email_delivery_failing" />
                ) : kind === 'cleanup_failing' ? (
                  <AlertKindGuidance kind="cleanup_failing" />
                ) : kind === 'cert_served_mismatch' ? (
                  <AlertKindGuidance kind="cert_served_mismatch" />
                ) : kind === 'mesh_link_down' ? (
                  <AlertKindGuidance kind="mesh_link_down" />
                ) : kind === 'ups_on_battery' ? (
                  <AlertKindGuidance kind="ups_on_battery" />
                ) : kind === 'deploy_duration_regression' ? (
                  <p className="text-sm text-muted-foreground">
                    {tRegression('hint')}
                  </p>
                ) : kind === 'deploy_failed' ||
                  kind === 'job_failing' ||
                  kind === 'monitor_down' ||
                  kind === 'monitor_unknown' ||
                  kind === 'secret_expiring' ||
                  kind === 'cost_anomaly' ? (
                  <AlertKindGuidance kind={kind} />
                ) : kind === 'budget_threshold' ? (
                  <p className="text-sm text-muted-foreground">
                    {t('budgetThreshold.hint')}
                  </p>
                ) : kind === 'version_skew' ? (
                  <p className="text-sm text-muted-foreground">
                    Fires while the running control plane is behind the latest
                    release on its configured update channel (Settings &gt;
                    Updates). Resolves once you upgrade.
                  </p>
                ) : (
                  <>
                    <Field>
                      <FieldLabel htmlFor="rule-restart-count">
                        Restart count threshold
                      </FieldLabel>
                      <Input
                        id="rule-restart-count"
                        type="number"
                        step="1"
                        min="1"
                        {...register('restartCountThreshold')}
                      />
                      <FieldError
                        errors={[formState.errors.restartCountThreshold]}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="rule-restart-window">
                        Restart window
                      </FieldLabel>
                      <Controller
                        control={control}
                        name="restartWindow"
                        render={({ field }) => (
                          <DurationInput
                            id="rule-restart-window"
                            value={field.value}
                            onChange={field.onChange}
                            onBlur={field.onBlur}
                          />
                        )}
                      />
                      <FieldError errors={[formState.errors.restartWindow]} />
                    </Field>
                  </>
                )}
              </div>
            }
            footer={
              <>
                {createRule.isError ? (
                  <p className="text-sm text-destructive">
                    {createRule.error.message}
                  </p>
                ) : null}
                <Button type="submit" disabled={createRule.isPending}>
                  {createRule.isPending ? 'Creating...' : 'Create rule'}
                </Button>
              </>
            }
          />
        </form>
      </div>
    </ModalShell>
  )
}
