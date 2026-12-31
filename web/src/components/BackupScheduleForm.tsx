import i18n from 'i18next'
import { useState, type ReactNode } from 'react'
import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { backupScheduleCommand } from '../lib/createCommands'
import { zodResolver } from '@hookform/resolvers/zod'
import {
  fillIfEmpty,
  pickBackupTarget,
  readLastBackupTarget,
  rememberBackupTarget,
} from '../lib/formPrefill'
import { Controller, useForm } from 'react-hook-form'
import { ClockGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useBackupTargetsOptional } from '../queries/backupTargets'
import {
  useClearDatabaseBackupSchedule,
  useSetDatabaseBackupSchedule,
} from '../queries/databases'
import { parseCron } from '../lib/cronNext'
import { BackupOutcomeLine } from './backups/BackupOutcomeLine'
import { CronPreview } from './CronPreview'
import { LoadError } from './LoadError'
import { useTranslation } from 'react-i18next'
import { BackupSchedulePauseControl } from './BackupSchedulePauseControl'
import { useSetDatabaseBackupPaused } from '../queries/backupSchedulePause'
import type { DatabaseResource } from '../types/databaseDetail'
import type { BackupTarget } from '../types/backupTarget'
import {
  fromCron,
  scheduleRetentionSummary,
  scheduleSchema,
  toCron,
  type ScheduleFormValues,
} from '../lib/cronSchedule'
import { CronScheduleFields } from './CronScheduleFields'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { ZoneInput } from './schedule/ZoneInput'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import {
  BACKUP_CRON_PRESETS,
  CUSTOM_PRESET_ID,
  RETENTION_PRESETS,
  presetIdFor,
  retentionIdFor,
} from '../lib/cronPresets'

function scheduleSummary(database: DatabaseResource): string {
  const retention = scheduleRetentionSummary(
    database.backup_retain,
    database.backup_retain_days,
  )
  return i18n.t('backups:scheduleFields.runsOn', {
    schedule: database.backup_schedule,
    retention,
  })
}

function toFieldValues(database: DatabaseResource): ScheduleFormValues {
  return {
    targetId: database.backup_target_id ?? '',
    retain: String(
      database.backup_retain ?? (database.backup_schedule ? 0 : 7),
    ),
    retainDays: String(database.backup_retain_days ?? 0),
    ...fromCron(database.backup_schedule),
  }
}

export function BackupScheduleForm({
  database,
}: {
  database: DatabaseResource
}) {
  const targetsQuery = useBackupTargetsOptional()
  const targets = targetsQuery.data ?? []
  const { t } = useTranslation('backups')
  const setSchedule = useSetDatabaseBackupSchedule()
  const clearSchedule = useClearDatabaseBackupSchedule()
  const pauseSchedule = useSetDatabaseBackupPaused(database.name)
  const scheduled = !!database.backup_schedule

  function handleSubmit(values: ScheduleFormValues, zone?: string) {
    setSchedule.mutate(
      {
        timezone: zone?.trim() ?? '',
        name: database.name,
        targetId: values.targetId,
        schedule: toCron(values),
        retain: Math.round(Number(values.retain)),
        retainDays: Math.round(Number(values.retainDays)),
      },
      {
        onSuccess: () => {
          rememberBackupTarget(values.targetId)
          toast.add({ title: t('scheduleFields.saved'), type: 'success' })
        },
        onError: (error) => {
          toast.add({
            title: t('scheduleFields.saveFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleClear() {
    clearSchedule.mutate(database.name, {
      onSuccess: () => {
        toast.add({ title: t('scheduleFields.removed'), type: 'success' })
      },
      onError: (error) => {
        toast.add({
          title: t('scheduleFields.removeFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  // A failed read is not "no targets", which would hide the schedule.
  if (targetsQuery.isError && !targetsQuery.data) {
    return (
      <LoadError
        title={t('scheduleForm.targetsError')}
        error={targetsQuery.error}
        onRetry={() => void targetsQuery.refetch()}
      />
    )
  }

  return (
    <BackupScheduleFormView
      idPrefix="backup-schedule"
      savedZone={database.backup_timezone ?? ''}
      values={{
        ...toFieldValues(database),
        targetId: fillIfEmpty(
          database.backup_target_id ?? '',
          pickBackupTarget(targets, readLastBackupTarget()),
        ),
      }}
      scheduled={scheduled}
      summary={scheduled ? scheduleSummary(database) : t('scheduleFields.none')}
      targets={targets}
      submitPending={setSchedule.isPending}
      submitError={setSchedule.isError ? setSchedule.error.message : null}
      clearPending={clearSchedule.isPending}
      onSubmit={handleSubmit}
      onClear={handleClear}
      clearTarget={database.name}
      commandDatabase={database.name}
      pause={
        scheduled ? (
          <BackupSchedulePauseControl
            paused={database.backup_paused ?? false}
            mutation={pauseSchedule}
          />
        ) : null
      }
    />
  )
}

// Shared between BackupScheduleForm and VolumeBackupScheduleForm: same
// daily/weekly/custom-cron UI over the same field grammar (lib/cronSchedule.ts)
// for both resource kinds. Each caller owns its own data source and
// mutation wiring (the payload shapes differ: a database schedule call
// carries the database name and camelCase keys, a volume one is already
// scoped to app/volume and uses the API's own snake_case keys) and hands
// this view plain callbacks instead.
export function BackupScheduleFormView({
  idPrefix,
  values,
  scheduled,
  summary,
  targets,
  submitPending,
  submitError,
  clearPending,
  onSubmit,
  onClear,
  clearTarget,
  footer,
  pause,
  savedZone,
  commandDatabase,
}: {
  idPrefix: string
  values: ScheduleFormValues
  scheduled: boolean
  summary: string
  targets: BackupTarget[]
  submitPending: boolean
  submitError: string | null
  clearPending: boolean
  onSubmit: (values: ScheduleFormValues, zone?: string) => void
  onClear: () => void
  // Named in the confirm before the schedule is removed.
  clearTarget: string
  footer?: ReactNode
  pause?: ReactNode
  // Set to offer a time zone field; omitted for kinds that cannot store one.
  savedZone?: string
  // Only database schedules have a matching CLI command here.
  commandDatabase?: string
}) {
  const t = useUntypedNamespaceT('backups')
  const [editedZone, setZone] = useState<string>()
  const [confirmingClear, setConfirmingClear] = useState(false)
  const zone = editedZone ?? savedZone ?? ''
  const { control, register, handleSubmit, watch, formState, setValue } =
    useForm<ScheduleFormValues>({
      resolver: zodResolver(scheduleSchema),
      values,
      resetOptions: { keepDirtyValues: true },
    })

  const frequency = watch('frequency')
  const cronNow = toCron({
    frequency,
    time: watch('time'),
    weekday: watch('weekday'),
    customCron: watch('customCron'),
  })
  const schedulePreset = presetIdFor(cronNow, BACKUP_CRON_PRESETS)
  const retentionPreset = retentionIdFor(watch('retain'), watch('retainDays'))
  // Open Advanced when the saved schedule or retention matches no card.
  const [advancedOpen, setAdvancedOpen] = useState(
    presetIdFor(toCron(values), BACKUP_CRON_PRESETS) === CUSTOM_PRESET_ID ||
      retentionIdFor(values.retain, values.retainDays) === CUSTOM_PRESET_ID,
  )

  const scheduleCards: PresetCard[] = [
    ...BACKUP_CRON_PRESETS.map((p) => ({
      id: p.id,
      label: t(`scheduleForm.presets.${p.id}.label`),
      caption: t(`scheduleForm.presets.${p.id}.caption`),
    })),
    ...(schedulePreset === CUSTOM_PRESET_ID
      ? [
          {
            id: CUSTOM_PRESET_ID,
            label: t('scheduleForm.presets.custom.label'),
            caption: cronNow,
          },
        ]
      : []),
  ]
  const retentionCards: PresetCard[] = [
    ...RETENTION_PRESETS.map((p) => ({
      id: p.id,
      label: t(`scheduleForm.retention.${p.id}.label`),
      caption: t(`scheduleForm.retention.${p.id}.caption`),
    })),
    ...(retentionPreset === CUSTOM_PRESET_ID
      ? [
          {
            id: CUSTOM_PRESET_ID,
            label: t('scheduleForm.presets.custom.label'),
            caption: t('scheduleForm.retention.customCaption'),
          },
        ]
      : []),
  ]

  function pickSchedule(id: string) {
    const preset = BACKUP_CRON_PRESETS.find((p) => p.id === id)
    if (!preset) {
      setAdvancedOpen(true)
      return
    }
    const next = fromCron(preset.cron)
    const opts = { shouldDirty: true, shouldValidate: true }
    setValue('frequency', next.frequency, opts)
    setValue('time', next.time, opts)
    setValue('weekday', next.weekday, opts)
    setValue('customCron', next.customCron, opts)
  }

  function pickRetention(id: string) {
    const preset = RETENTION_PRESETS.find((p) => p.id === id)
    if (!preset) {
      setAdvancedOpen(true)
      return
    }
    const opts = { shouldDirty: true, shouldValidate: true }
    setValue('retain', preset.retain, opts)
    setValue('retainDays', preset.retainDays, opts)
  }

  const targetNow = watch('targetId')
  const command =
    commandDatabase && targetNow && parseCron(cronNow)
      ? backupScheduleCommand(activeClient(), {
          database: commandDatabase,
          targetId: targetNow,
          cron: cronNow,
          timezone: savedZone === undefined ? undefined : zone,
          retain: Number(watch('retain')) || 0,
          retainDays: Number(watch('retainDays')) || 0,
        })
      : null

  // No backup targets to schedule against yet: the trigger row already
  // shows the "connect a target" prompt in this same card, so this
  // section stays hidden rather than duplicating that message.
  if (targets.length === 0) {
    return null
  }

  const submit = handleSubmit(
    (v) => {
      onSubmit(v, zone)
    },
    () => {
      setAdvancedOpen(true)
    },
  )

  return (
    <div className="space-y-3 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="flex items-center gap-1.5 text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            <ClockGlassIcon className="size-5" aria-hidden="true" />
            {t('scheduleFields.heading')}
          </h3>
          <p className="text-sm text-muted-foreground">{summary}</p>
        </div>
        {scheduled ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setConfirmingClear(true)}
            disabled={clearPending}
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
            {clearPending
              ? t('scheduleFields.removing')
              : t('scheduleFields.remove')}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirmingClear}
        onOpenChange={setConfirmingClear}
        title={t('scheduleForm.removeTitle')}
        description={t('scheduleForm.removeBody', { name: clearTarget })}
        confirmLabel={t('scheduleForm.removeConfirm')}
        tone="destructive"
        onConfirm={() => {
          setConfirmingClear(false)
          onClear()
        }}
      />

      {pause}

      <RecommendFirstShell
        label={t('scheduleForm.formLabel')}
        advancedLabel={t('scheduleForm.advanced')}
        advancedOpen={advancedOpen}
        onAdvancedChange={setAdvancedOpen}
        onSubmit={() => {
          void submit()
        }}
        recommended={
          <div className="space-y-3">
            <Field className="sm:max-w-xs">
              <FieldLabel htmlFor={`${idPrefix}-target`}>
                {t('scheduleFields.target')}
              </FieldLabel>
              <Controller
                control={control}
                name="targetId"
                render={({ field }) => (
                  <Select
                    value={field.value}
                    onValueChange={(value: string | null) => {
                      field.onChange(value ?? '')
                    }}
                  >
                    <SelectTrigger id={`${idPrefix}-target`} className="w-full">
                      <SelectValue
                        placeholder={t('scheduleFields.chooseTarget')}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      {targets.map((target) => (
                        <SelectItem key={target.id} value={target.id}>
                          {target.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
              <FieldError errors={[formState.errors.targetId]} />
            </Field>
            <PresetCards
              cards={scheduleCards}
              value={schedulePreset}
              onChange={pickSchedule}
              ariaLabel={t('scheduleForm.scheduleLabel')}
              className="sm:grid-cols-4 lg:grid-cols-4"
            />
            {savedZone !== undefined ? (
              <Field className="sm:max-w-xs">
                <FieldLabel htmlFor={`${idPrefix}-timezone`}>
                  {t('scheduleForm.timezoneLabel')}
                </FieldLabel>
                <ZoneInput
                  id={`${idPrefix}-timezone`}
                  placeholder="UTC"
                  value={zone}
                  onChange={(e) => {
                    setZone(e.target.value)
                  }}
                />
                <FieldDescription>
                  {t('scheduleForm.timezoneHint')}
                </FieldDescription>
              </Field>
            ) : null}
            {parseCron(cronNow) ? (
              // The scheduler reads an empty zone as UTC, as CronPreview does.
              <CronPreview cron={cronNow} timezone={zone} />
            ) : null}
            <PresetCards
              cards={retentionCards}
              value={retentionPreset}
              onChange={pickRetention}
              ariaLabel={t('scheduleForm.retentionLabel')}
              className="sm:grid-cols-4 lg:grid-cols-4"
            />
            <BackupOutcomeLine
              name={clearTarget}
              target={targets.find((v) => v.id === watch('targetId'))?.name}
              cron={cronNow}
              timezone={zone}
              retain={watch('retain')}
              retainDays={watch('retainDays')}
            />
          </div>
        }
        advanced={
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <CronScheduleFields<ScheduleFormValues>
              idPrefix={idPrefix}
              control={control}
              register={register}
              formState={formState}
              frequency={frequency}
              timezone={savedZone === undefined ? 'UTC' : zone}
            />
            <Field>
              <FieldLabel htmlFor={`${idPrefix}-retain`}>
                {t('scheduleFields.keepLast')}
              </FieldLabel>
              <Input
                id={`${idPrefix}-retain`}
                inputMode="numeric"
                className="max-w-32"
                {...register('retain')}
              />
              <FieldDescription>
                {t('scheduleFields.noCountLimit')}
              </FieldDescription>
              <FieldError errors={[formState.errors.retain]} />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${idPrefix}-retain-days`}>
                {t('scheduleFields.deleteOlder')}
              </FieldLabel>
              <Input
                id={`${idPrefix}-retain-days`}
                inputMode="numeric"
                className="max-w-32"
                {...register('retainDays')}
              />
              <FieldDescription>
                {t('scheduleFields.noAgeLimit')}
              </FieldDescription>
              <FieldError errors={[formState.errors.retainDays]} />
            </Field>
          </div>
        }
        footer={
          <>
            {commandDatabase ? <CopyCommandButton command={command} /> : null}
            <Button type="submit" size="sm" disabled={submitPending}>
              {submitPending
                ? t('scheduleFields.saving')
                : scheduled
                  ? t('scheduleFields.update')
                  : t('scheduleFields.enable')}
            </Button>
          </>
        }
      />

      {submitError ? (
        <Alert variant="destructive">
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      ) : null}
      {footer}
    </div>
  )
}
