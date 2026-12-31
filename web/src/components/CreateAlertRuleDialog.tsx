// spec: 203d9f11dd8a

import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { alertRequestCommand } from '../lib/createCommands'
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
  DB_SIZE_METRIC_PREFIX,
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
import { QueueRuleFields } from './QueueRuleFields'
import {
  ThresholdDatabaseField,
  type ThresholdDatabaseShape,
} from './ThresholdDatabaseField'
import { useQuery } from '@tanstack/react-query'
import { appDetailQueryOptions } from '../queries/apps'
import { linkedDatabases } from './overview/wiringModel'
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
import type { CreateAlertRuleRequest } from '../types/alerts'
import { isScheduledTaskKind } from '../types/alerts'
import { AlertPreviewChart } from './AlertPreviewChart'
import { AlertOutcomeLine, AlertUsageSuggestion } from './AlertRuleHints'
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
import { alertLibT } from '@/lib/notificationChannelForm'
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
  extra,
  notice,
  onClose,
}: {
  appName: string
  volumes?: AppVolume[]
  /** Opens the dialog at once with these values, e.g. from a query result. */
  prefill?: Partial<AlertRuleFormInput>
  /** Request fields the form has no input for, kept when duplicating a rule. */
  extra?: Partial<CreateAlertRuleRequest>
  notice?: string
  onClose?: () => void
}) {
  const [open, setOpen] = useState(prefill !== undefined)
  const createRule = useCreateAlertRule(appName)
  const channelsQuery = useNotificationChannelsOptional()
  const channels = channelsQuery.data ?? []
  const { t } = useTranslation('observability')
  const { t: tUi } = useTranslation('alertUi')
  const { t: tAlert } = useTranslation('alertSetup')
  const { t: tRegression } = useTranslation('alertRegression')
  const scheduledTasksQuery = useScheduledTasks(appName)
  const scheduledTasks = scheduledTasksQuery.data ?? []
  const databasesQuery = useDatabases()
  // null data means the monitors API is off, so the kind is not offered.
  const monitorsEnabled = Boolean(useMonitors().data)
  const databases = databasesQuery.data ?? []
  const appQuery = useQuery({
    ...appDetailQueryOptions(appName),
    enabled: open,
  })
  const linked = appQuery.data ? linkedDatabases(appQuery.data) : []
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
    // The database size rule needs a linked database to watch.
    ...ALERT_PRESETS.filter(
      (preset) => !preset.metricPrefix || linked.length > 0,
    ).map((preset) => ({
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
      setValue('thresholdDatabase', d.thresholdDatabase)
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
    const database = preset.metricPrefix ? (linked[0] ?? '') : ''
    setValue('thresholdDatabase', database)
    if (preset.metricPrefix)
      setValue('metric', DB_SIZE_METRIC_PREFIX + database)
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

  const ruleDraft = alertRuleFormSchema.safeParse(watch())
  const command = ruleDraft.success
    ? alertRequestCommand(
        activeClient(),
        appName,
        buildAlertRuleRequest(ruleDraft.data, appName, extra),
      )
    : null

  const onSubmit = handleSubmit(
    (values) => {
      const req = buildAlertRuleRequest(values, appName, extra)
      createRule.mutate(req, {
        onSuccess: () => {
          handleOpenChange(false)
          toast.add({
            title: tUi('ruleForm.created', { name: req.name }),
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
            {tUi('ruleForm.createTrigger')}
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
            {tUi('ruleForm.createTitle')}
          </DialogTitle>
          <DialogDescription>
            {tPreset('presets.description')}
          </DialogDescription>
        </ModalHeader>
        {notice ? (
          <p role="alert" className="text-sm text-warning">
            {notice}
          </p>
        ) : null}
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
                {selectedPreset === 'db_size' && !advancedOpen ? (
                  <ThresholdDatabaseField
                    idPrefix="rule-preset"
                    appName={appName}
                    control={
                      control as unknown as Control<ThresholdDatabaseShape>
                    }
                  />
                ) : null}
                <Field>
                  <FieldLabel htmlFor="rule-name">
                    {tUi('ruleForm.name')}
                  </FieldLabel>
                  <Input
                    id="rule-name"
                    placeholder={tUi('ruleForm.namePlaceholder')}
                    {...register('name')}
                  />
                  <FieldError errors={[formState.errors.name]} />
                </Field>

                <Field>
                  <FieldLabel htmlFor="rule-channel">
                    {tUi('ruleForm.notifyChannel')}
                  </FieldLabel>
                  {channels.length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      {tUi('ruleForm.noChannels')}{' '}
                      <a
                        href="/settings/notification-channels"
                        target="_blank"
                        rel="noreferrer"
                        className="underline"
                      >
                        {tUi('ruleForm.openChannels')}
                      </a>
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
                              <SelectValue
                                placeholder={tUi('ruleForm.chooseChannel')}
                              />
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
                        {tUi('ruleForm.reuseCreate')}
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
                  <FieldLabel htmlFor="rule-enabled">
                    {tUi('ruleForm.enabled')}
                  </FieldLabel>
                </Field>
              </>
            }
            advanced={
              <div className="space-y-4">
                <Field>
                  <FieldLabel htmlFor="rule-kind">
                    {tUi('ruleForm.kind')}
                  </FieldLabel>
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
                          if (next === 'queue_backlog') {
                            setValue('metric', '')
                            setValue('threshold', 100)
                            setValue('forDuration', '5m')
                          }
                          if (next === 'queue_failures') {
                            setValue('metric', '')
                            setValue('threshold', 0)
                            setValue('forDuration', '10m')
                          }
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

                {kind === 'queue_backlog' || kind === 'queue_failures' ? (
                  <QueueRuleFields
                    idPrefix="rule"
                    appName={appName}
                    kind={kind}
                    metric={watch('metric')}
                    forDuration={watch('forDuration')}
                    threshold={String(
                      (watch('threshold') as string | number | undefined) ?? '',
                    )}
                    errors={formState.errors}
                    onMetric={(v) => {
                      setValue('metric', v, { shouldDirty: true })
                    }}
                    onForDuration={(v) => {
                      setValue('forDuration', v, { shouldDirty: true })
                    }}
                    onThreshold={(v) => {
                      setValue('threshold', v, { shouldDirty: true })
                    }}
                  />
                ) : isTrafficKind(kind) ? (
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
                    {tUi('ruleForm.certExpiryHint')}
                  </p>
                ) : kind === 'patch_status' ? (
                  <p className="text-sm text-muted-foreground">
                    {tUi('ruleForm.patchStatusHint', {
                      threshold: DEFAULT_PATCH_STATUS_THRESHOLD,
                    })}
                  </p>
                ) : kind === 'replica_lag' || kind === 'backup_duration' ? (
                  <p className="text-sm text-muted-foreground">
                    {alertLibT(`summary.${kind}`)}
                  </p>
                ) : kind === 'node_disk_space' ? (
                  <AlertKindGuidance kind="node_disk_space" />
                ) : kind === 'node_cert_expiring' ? (
                  <p className="text-sm text-muted-foreground">
                    {tUi('ruleForm.nodeCertHint')}
                  </p>
                ) : kind === 'node_offline' ? (
                  <p className="text-sm text-muted-foreground">
                    {tUi('ruleForm.nodeOfflineHint')}
                  </p>
                ) : kind === 'node_resource_usage' ? (
                  <p className="text-sm text-muted-foreground">
                    {tUi('ruleForm.nodeUsageHint', {
                      cpu: DEFAULT_NODE_CPU_THRESHOLD_PERCENT,
                      memory: DEFAULT_NODE_MEMORY_THRESHOLD_GIB,
                    })}
                  </p>
                ) : kind === 'control_plane_backup_stale' ||
                  kind === 'log_archive_stale' ? (
                  <>
                    <p className="text-sm text-muted-foreground">
                      {kind === 'log_archive_stale'
                        ? tUi('ruleForm.logArchiveHint')
                        : tUi('ruleForm.backupStaleHint')}
                    </p>
                    <Field>
                      <FieldLabel htmlFor="rule-cp-backup-max-age">
                        {tUi('ruleForm.maxAge')}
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
                          ? tUi('ruleForm.logArchiveMaxAge')
                          : tUi('ruleForm.backupMaxAge')}
                      </FieldDescription>
                      <FieldError errors={[formState.errors.forDuration]} />
                    </Field>
                  </>
                ) : kind === 'domain_health' ? (
                  <>
                    <p className="text-sm text-muted-foreground">
                      {tUi('ruleForm.domainHealthHint')}
                    </p>
                    <Field>
                      <FieldLabel htmlFor="rule-domain-health-for-duration">
                        {tUi('ruleForm.forDuration')}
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
                        {tUi('ruleForm.domainHealthFor')}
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
                      <FieldLabel htmlFor="rule-metric">
                        {tUi('ruleForm.metric')}
                      </FieldLabel>
                      <Controller
                        control={control}
                        name="metric"
                        render={({ field }) => (
                          <Select
                            value={field.value}
                            onValueChange={field.onChange}
                          >
                            <SelectTrigger id="rule-metric" className="w-full">
                              <SelectValue
                                placeholder={tUi('ruleForm.chooseMetric')}
                              />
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
                    <ThresholdDatabaseField
                      idPrefix="rule"
                      appName={appName}
                      control={
                        control as unknown as Control<ThresholdDatabaseShape>
                      }
                    />

                    <div className="flex gap-2">
                      <Field className="w-40 shrink-0">
                        <FieldLabel htmlFor="rule-comparator">
                          {tUi('ruleForm.comparator')}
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
                          {tUi('ruleForm.threshold')}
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

                    <AlertUsageSuggestion
                      appName={appName}
                      metric={previewMetric}
                      comparator={previewComparator}
                      autoFill={
                        !formState.dirtyFields.threshold &&
                        prefill?.threshold === undefined &&
                        selectedPreset === CUSTOM_PRESET_ID
                      }
                      onFill={(value, typed) => {
                        setValue('threshold', value, {
                          shouldDirty: typed,
                          shouldValidate: true,
                        })
                      }}
                    />

                    {prefill ? null : previewChart}

                    <Field>
                      <FieldLabel htmlFor="rule-for-duration">
                        {tUi('ruleForm.forDuration')}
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
                        {tUi('ruleForm.scheduledTask')}
                      </FieldLabel>
                      {scheduledTasks.length === 0 ? (
                        <p className="text-sm text-muted-foreground">
                          {tUi('ruleForm.noScheduledTasks')}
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
                                <SelectValue
                                  placeholder={tUi(
                                    'ruleForm.chooseScheduledTask',
                                  )}
                                />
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
                        {tUi('ruleForm.failuresThreshold')}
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
                    {tUi('ruleForm.versionSkewHint')}
                  </p>
                ) : (
                  <>
                    <Field>
                      <FieldLabel htmlFor="rule-restart-count">
                        {tUi('ruleForm.restartCount')}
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
                        {tUi('ruleForm.restartWindow')}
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
                  <p role="alert" className="text-sm text-destructive">
                    {createRule.error.message}
                  </p>
                ) : null}
                <CopyCommandButton command={command} />
                <Button type="submit" disabled={createRule.isPending}>
                  {createRule.isPending
                    ? tUi('ruleForm.creating')
                    : tUi('ruleForm.createTrigger')}
                </Button>
              </>
            }
          />
          <AlertOutcomeLine
            appName={appName}
            values={watch()}
            channel={channels.find((c) => c.id === selectedChannelId)}
          />
        </form>
      </div>
    </ModalShell>
  )
}
