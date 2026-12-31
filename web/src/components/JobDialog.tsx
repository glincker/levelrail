import { lazy, Suspense, useEffect, useState } from 'react'
import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { jobRequestCommand } from '../lib/createCommands'
import { useInstanceZone } from '@/hooks/useInstanceZone'
import { ZoneInput } from './schedule/ZoneInput'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import {
  CirclePlusGlassIcon,
  CopyGlassIcon,
  PencilGlassIcon,
} from '@thesvg/ui-react'
import { NativeSelect } from '@/components/ui/native-select'
import { useDiscardConfirm } from '@/hooks/useUnsavedGuard'
import { useAppListOptional } from '../queries/apps'
import { toCopyRequest, toCopyValues } from '../lib/jobCopy'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import {
  useCreateScheduledTask,
  useUpdateScheduledTask,
} from '../queries/scheduledTasks'
import type {
  ScheduledTask,
  ScheduledTaskCatchUp,
  ScheduledTaskConcurrencyPolicy,
  ScheduledTaskMode,
} from '../types/scheduledTasks'
import {
  DEFAULT_JOB_VALUES,
  jobSchema,
  toFormValues,
  toRequest,
  type JobFormValues,
} from '../lib/jobForm'
import { fromCron, toCron } from '../lib/cronSchedule'
import {
  CUSTOM_PRESET_ID,
  JOB_CRON_PRESETS,
  presetIdFor,
} from '../lib/cronPresets'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { jobErrorMessage } from '../lib/jobAccess'
import { CronScheduleFields } from './CronScheduleFields'
import { CronPreview } from './CronPreview'
import { JobChainField } from './JobChainField'
import { JobHeartbeatFields } from './JobHeartbeatFields'
import {
  EMPTY_HEARTBEAT,
  heartbeatIncomplete,
  heartbeatRequest,
} from './jobHeartbeat'
import { JobOutcomeLine, SavedCommandChips } from './JobDialogExtras'

const JobHttpFields = lazy(() =>
  import('./JobHttpFields').then((m) => ({ default: m.JobHttpFields })),
)

const JobGuardsSection = lazy(() => import('./JobGuardsSection'))

export function JobDialog({
  appName,
  task,
  jobs = [],
  duplicateOf,
  onCreated,
}: {
  appName: string
  task?: ScheduledTask
  // The app's other jobs, offered as the upstream of a chain.
  jobs?: ScheduledTask[]
  // Opens a create form prefilled from this job.
  duplicateOf?: ScheduledTask
  onCreated?: (task: ScheduledTask, app: string) => void
}) {
  const t = useUntypedNamespaceT('jobs')
  const tu = t
  const [open, setOpen] = useState(false)
  const isEdit = task !== undefined
  const [target, setTarget] = useState(appName)
  const sameApp = target === appName
  const apps = useAppListOptional(open && duplicateOf !== undefined)
  const createTask = useCreateScheduledTask(target)
  const updateTask = useUpdateScheduledTask(appName)
  const mutation = isEdit ? updateTask : createTask
  const specManaged = task?.source === 'spec'

  const fresh = !isEdit && duplicateOf === undefined
  const instanceZone = useInstanceZone(open && fresh)
  const defaultValues = task
    ? toFormValues(task)
    : duplicateOf
      ? toCopyValues(duplicateOf, jobs)
      : { ...DEFAULT_JOB_VALUES, timezone: instanceZone }
  const { control, register, handleSubmit, formState, reset, watch, setValue } =
    useForm<JobFormValues>({
      resolver: zodResolver(jobSchema),
      defaultValues,
    })

  // The zone arrives after the form opens; anything already edited stays.
  useEffect(() => {
    if (!open || !fresh) return
    reset(
      { ...DEFAULT_JOB_VALUES, timezone: instanceZone },
      { keepDirtyValues: true },
    )
  }, [open, fresh, instanceZone, reset])

  const [heartbeat, setHeartbeat] = useState(EMPTY_HEARTBEAT)
  const [heartbeatError, setHeartbeatError] = useState(false)

  const values = watch()
  const frequency = watch('frequency')
  const mode = watch('mode')
  const catchUp = watch('catchUp')
  const timezone = watch('timezone')
  const chained = watch('afterJob') !== ''
  const cron = toCron({
    frequency,
    time: watch('time'),
    weekday: watch('weekday'),
    customCron: watch('customCron'),
  })

  const cronPresetId = presetIdFor(cron, JOB_CRON_PRESETS)
  // Custom stays open while the user edits, even if the cron briefly equals a preset.
  const [customPicked, setCustomPicked] = useState(false)
  const showCustom = customPicked || cronPresetId === CUSTOM_PRESET_ID
  const presetId = showCustom ? CUSTOM_PRESET_ID : cronPresetId
  const presetCards: PresetCard[] = [
    ...JOB_CRON_PRESETS.map((p) => ({
      id: p.id,
      label: tu(`dialog.presets.${p.id}`),
      caption: p.cron,
    })),
    {
      id: CUSTOM_PRESET_ID,
      label: tu('dialog.presets.custom'),
      caption: showCustom ? cron : tu('dialog.presets.customCaption'),
    },
  ]

  function pickPreset(id: string) {
    const opts = { shouldDirty: true, shouldValidate: true }
    if (id === CUSTOM_PRESET_ID) {
      setCustomPicked(true)
      setValue('frequency', 'custom', opts)
      setValue('customCron', cron, opts)
      return
    }
    const preset = JOB_CRON_PRESETS.find((p) => p.id === id)
    if (!preset) return
    setCustomPicked(false)
    const next = fromCron(preset.cron)
    setValue('frequency', next.frequency, opts)
    setValue('time', next.time, opts)
    setValue('weekday', next.weekday, opts)
    setValue('customCron', next.customCron, opts)
  }

  function handleOpenChange(next: boolean) {
    setOpen(next)
    // Also on open: the task may have changed since the form was last reset.
    reset(defaultValues)
    setTarget(appName)
    setHeartbeat(EMPTY_HEARTBEAT)
    setHeartbeatError(false)
    if (!next) {
      setCustomPicked(false)
      mutation.reset()
    }
  }

  // Read outside the && so react-hook-form always tracks it.
  const { isDirty, dirtyFields } = formState
  const edited = isDirty && Object.keys(dirtyFields).length > 0
  const discard = useDiscardConfirm(
    open && (edited || target !== appName || heartbeat !== EMPTY_HEARTBEAT),
    () => handleOpenChange(false),
  )

  const jobDraft = isEdit ? undefined : jobSchema.safeParse(values)
  const command = jobDraft?.success
    ? jobRequestCommand(
        activeClient(),
        target,
        duplicateOf
          ? toCopyRequest(jobDraft.data, duplicateOf)
          : toRequest(jobDraft.data),
      )
    : null

  const onSubmit = handleSubmit((submitted) => {
    const req = duplicateOf
      ? toCopyRequest(submitted, duplicateOf)
      : toRequest(submitted, task)
    // On edit the guard rails section owns these, saved by its own partial PUT.
    if (isEdit) {
      delete req.concurrency_policy
      delete req.timeout_seconds
      req.after_job = submitted.afterJob
    }
    if (heartbeatIncomplete(heartbeat)) {
      setHeartbeatError(true)
      return
    }
    Object.assign(req, heartbeatRequest(heartbeat))
    const onSuccess = () => {
      handleOpenChange(false)
      toast.add({
        title: isEdit
          ? t('dialog.updated')
          : sameApp
            ? t('dialog.created')
            : t('dialog.duplicatedTo', { app: target }),
        type: 'success',
      })
    }
    if (isEdit) {
      updateTask.mutate({ id: task.id, req }, { onSuccess })
    } else {
      createTask.mutate(req, {
        onSuccess: (created) => {
          onSuccess()
          onCreated?.(created, target)
        },
      })
    }
  })

  const numberField = (
    id: string,
    name: keyof JobFormValues,
    label: string,
    hint?: string,
  ) => (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input id={id} inputMode="numeric" {...register(name)} />
      {hint ? <FieldDescription>{hint}</FieldDescription> : null}
      <FieldError
        errors={[
          formState.errors[name] && { message: t('dialog.wholeNumber') },
        ]}
      />
    </Field>
  )

  return (
    <ModalShell
      size="md"
      focusBody
      open={open}
      onOpenChange={(next) =>
        next ? handleOpenChange(true) : discard.requestClose()
      }
      title={
        isEdit
          ? t('dialog.editTitle')
          : duplicateOf
            ? t('dialog.duplicateTitle')
            : t('dialog.createTitle')
      }
      subtitle={duplicateOf ? t('dialog.duplicateHint') : t('description')}
      trigger={
        <DialogTrigger
          render={
            isEdit ? (
              <Button variant="outline" size="sm" disabled={specManaged}>
                <PencilGlassIcon className="size-5" aria-hidden="true" />
                {t('dialog.edit')}
              </Button>
            ) : duplicateOf ? (
              <Button variant="outline" size="sm">
                <CopyGlassIcon className="size-5" aria-hidden="true" />
                {t('dialog.duplicate')}
              </Button>
            ) : (
              <Button size="sm">
                <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
                {t('dialog.createTrigger')}
              </Button>
            )
          }
        />
      }
    >
      <form
        onSubmit={(e) => {
          void onSubmit(e)
        }}
        className="space-y-4"
      >
        {duplicateOf ? (
          <Field>
            <FieldLabel htmlFor="job-target-app">
              {t('dialog.duplicateApp')}
            </FieldLabel>
            <NativeSelect
              id="job-target-app"
              className="w-full"
              value={target}
              onChange={(e) => {
                setTarget(e.target.value)
                // A chain cannot cross apps.
                if (e.target.value !== appName) setValue('afterJob', '')
                mutation.reset()
              }}
            >
              <option value={appName}>{appName}</option>
              {(apps.data ?? [])
                .filter((a) => a.name !== appName)
                .map((a) => (
                  <option key={a.name} value={a.name}>
                    {a.name}
                  </option>
                ))}
            </NativeSelect>
          </Field>
        ) : null}

        <Field>
          <FieldLabel htmlFor="job-name">{t('dialog.name')}</FieldLabel>
          <Input
            id="job-name"
            placeholder={t('dialog.namePlaceholder')}
            {...register('name')}
          />
          <FieldDescription>{t('dialog.nameHint')}</FieldDescription>
          <FieldError
            errors={[
              formState.errors.name && { message: t('dialog.nameInvalid') },
            ]}
          />
        </Field>

        <Field>
          <FieldLabel htmlFor="job-mode">{t('dialog.modeLabel')}</FieldLabel>
          <Controller
            control={control}
            name="mode"
            render={({ field }) => (
              <Select<ScheduledTaskMode>
                value={field.value}
                onValueChange={(value) => {
                  field.onChange(value ?? 'fresh')
                }}
              >
                <SelectTrigger id="job-mode" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="fresh">{t('mode.fresh')}</SelectItem>
                  <SelectItem value="exec">{t('mode.exec')}</SelectItem>
                  <SelectItem value="http">{t('mode.http')}</SelectItem>
                </SelectContent>
              </Select>
            )}
          />
          <FieldDescription>{t(`dialog.modeHint.${mode}`)}</FieldDescription>
        </Field>

        {mode === 'http' ? (
          <Suspense fallback={null}>
            <JobHttpFields
              control={control}
              register={register}
              formState={formState}
            />
          </Suspense>
        ) : (
          <Field>
            <FieldLabel htmlFor="job-command">{t('dialog.command')}</FieldLabel>
            <Input
              id="job-command"
              placeholder={t('dialog.commandPlaceholder')}
              {...register('command')}
            />
            <FieldDescription>{t('dialog.commandHint')}</FieldDescription>
            {open ? (
              <SavedCommandChips
                app={target}
                onPick={(command) => {
                  setValue('command', command, {
                    shouldDirty: true,
                    shouldValidate: true,
                  })
                }}
              />
            ) : null}
            <FieldError
              errors={[
                formState.errors.command && {
                  message: t('dialog.commandRequired'),
                },
              ]}
            />
          </Field>
        )}

        {sameApp ? (
          <JobChainField jobs={jobs} task={task} field={register('afterJob')} />
        ) : null}

        {chained ? null : (
          <>
            <PresetCards
              cards={presetCards}
              value={presetId}
              onChange={pickPreset}
              ariaLabel={tu('dialog.presetsLabel')}
              className="sm:grid-cols-4 lg:grid-cols-4"
            />
            {showCustom ? (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <CronScheduleFields<JobFormValues>
                  idPrefix="job-schedule"
                  control={control}
                  register={register}
                  formState={formState}
                  frequency={frequency}
                />
              </div>
            ) : null}

            <Field>
              <FieldLabel htmlFor="job-timezone">
                {t('dialog.timezone')}
              </FieldLabel>
              <ZoneInput id="job-timezone" {...register('timezone')} />
              <FieldDescription>{t('dialog.timezoneHint')}</FieldDescription>
              <FieldError
                errors={[
                  formState.errors.timezone && {
                    message: t('dialog.timezoneRequired'),
                  },
                ]}
              />
            </Field>

            <CronPreview cron={cron} timezone={timezone} />
          </>
        )}

        {isEdit ? null : (
          <Field>
            <FieldLabel htmlFor="job-concurrency">
              {t('dialog.concurrencyLabel')}
            </FieldLabel>
            <Controller
              control={control}
              name="concurrencyPolicy"
              render={({ field }) => (
                <Select<ScheduledTaskConcurrencyPolicy>
                  value={field.value}
                  onValueChange={(value) => {
                    field.onChange(value ?? 'forbid')
                  }}
                >
                  <SelectTrigger id="job-concurrency" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="allow">
                      {t('concurrency.allow')}
                    </SelectItem>
                    <SelectItem value="forbid">
                      {t('concurrency.forbid')}
                    </SelectItem>
                    <SelectItem value="replace">
                      {t('concurrency.replace')}
                    </SelectItem>
                    <SelectItem value="queue">
                      {t('concurrency.queue')}
                    </SelectItem>
                    <SelectItem value="queue-one">
                      {t('concurrency.queue-one')}
                    </SelectItem>
                  </SelectContent>
                </Select>
              )}
            />
            <FieldDescription>
              {t(`concurrencyHint.${watch('concurrencyPolicy')}`)}
            </FieldDescription>
          </Field>
        )}

        <Collapsible>
          <CollapsibleTrigger
            render={<Button type="button" variant="ghost" size="sm" />}
          >
            {t('dialog.advanced')}
          </CollapsibleTrigger>
          <CollapsiblePanel className="mt-3 space-y-4">
            {isEdit
              ? null
              : numberField(
                  'job-timeout',
                  'timeoutSeconds',
                  t('dialog.timeout'),
                  t('dialog.timeoutHint'),
                )}
            {numberField(
              'job-retries',
              'maxRetries',
              t('dialog.retries'),
              t('dialog.retriesHint'),
            )}
            {numberField(
              'job-backoff',
              'retryBackoffSeconds',
              t('dialog.backoff'),
            )}
            <Field>
              <FieldLabel htmlFor="job-catch-up">
                {t('dialog.catchUpLabel')}
              </FieldLabel>
              <Controller
                control={control}
                name="catchUp"
                render={({ field }) => (
                  <Select<ScheduledTaskCatchUp>
                    value={field.value}
                    onValueChange={(value) => {
                      field.onChange(value ?? 'skip')
                    }}
                  >
                    <SelectTrigger id="job-catch-up" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="skip">
                        {t('dialog.catchUp.skip')}
                      </SelectItem>
                      <SelectItem value="run_once">
                        {t('dialog.catchUp.run_once')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>
            {catchUp === 'run_once'
              ? numberField(
                  'job-lookback',
                  'catchUpLookbackSeconds',
                  t('dialog.lookback'),
                )
              : null}
            {mode === 'fresh'
              ? numberField(
                  'job-memory',
                  'memoryLimitMb',
                  t('dialog.memory'),
                  t('dialog.memoryHint'),
                )
              : null}
            {mode === 'fresh'
              ? numberField('job-cpu', 'cpuLimitMillis', t('dialog.cpu'))
              : null}
            {numberField(
              'job-warn',
              'warnAfterSeconds',
              t('dialog.warnAfter'),
              t('dialog.warnAfterHint'),
            )}
          </CollapsiblePanel>
        </Collapsible>

        <JobHeartbeatFields
          task={task}
          value={heartbeat}
          onChange={setHeartbeat}
          showError={heartbeatError}
        />

        <Field orientation="horizontal">
          <Controller
            control={control}
            name="enabled"
            render={({ field }) => (
              <Switch
                id="job-enabled"
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
          <FieldLabel htmlFor="job-enabled">{t('dialog.enabled')}</FieldLabel>
        </Field>

        {mutation.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {jobErrorMessage(mutation.error, t('accessRule'))}
          </p>
        ) : null}

        <JobOutcomeLine
          app={target}
          cron={cron}
          values={
            isEdit
              ? {
                  ...values,
                  concurrencyPolicy: defaultValues.concurrencyPolicy,
                }
              : values
          }
        />

        <ModalFooter>
          {isEdit ? null : <CopyCommandButton command={command} />}
          <Button type="submit" disabled={mutation.isPending}>
            {mutation.isPending
              ? isEdit
                ? t('dialog.saving')
                : t('dialog.creating')
              : isEdit
                ? t('dialog.save')
                : t('dialog.create')}
          </Button>
        </ModalFooter>
      </form>
      {isEdit && open ? (
        <Suspense fallback={null}>
          <JobGuardsSection appName={appName} task={task} />
        </Suspense>
      ) : null}
      {discard.node}
    </ModalShell>
  )
}
