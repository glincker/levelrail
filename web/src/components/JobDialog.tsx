import { lazy, Suspense, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { CirclePlusGlassIcon, PencilGlassIcon } from '@thesvg/ui-react'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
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
import { JobHttpFields } from './JobHttpFields'
import { JobChainField } from './JobChainField'

const JobGuardsSection = lazy(() => import('./JobGuardsSection'))

export function JobDialog({
  appName,
  task,
  jobs = [],
}: {
  appName: string
  task?: ScheduledTask
  // The app's other jobs, offered as the upstream of a chain.
  jobs?: ScheduledTask[]
}) {
  const t = useUntypedNamespaceT('jobs')
  const tu = t
  const [open, setOpen] = useState(false)
  const isEdit = task !== undefined
  const createTask = useCreateScheduledTask(appName)
  const updateTask = useUpdateScheduledTask(appName)
  const mutation = isEdit ? updateTask : createTask
  const specManaged = task?.source === 'spec'

  const defaultValues = task ? toFormValues(task) : DEFAULT_JOB_VALUES
  const { control, register, handleSubmit, formState, reset, watch, setValue } =
    useForm<JobFormValues>({
      resolver: zodResolver(jobSchema),
      defaultValues,
    })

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
    if (!next) {
      reset(defaultValues)
      setCustomPicked(false)
      mutation.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    const req = toRequest(values)
    // On edit the guard rails section owns these, saved by its own partial PUT.
    if (isEdit) {
      delete req.concurrency_policy
      delete req.timeout_seconds
      req.after_job = values.afterJob
    }
    const onSuccess = () => {
      handleOpenChange(false)
      toast.add({
        title: isEdit ? t('dialog.updated') : t('dialog.created'),
        type: 'success',
      })
    }
    if (isEdit) {
      updateTask.mutate({ id: task.id, req }, { onSuccess })
    } else {
      createTask.mutate(req, { onSuccess })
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
    <Sheet open={open} onOpenChange={handleOpenChange}>
      <SheetTrigger
        render={
          isEdit ? (
            <Button variant="outline" size="sm" disabled={specManaged}>
              <PencilGlassIcon className="size-5" aria-hidden="true" />
              {t('dialog.edit')}
            </Button>
          ) : (
            <Button size="sm">
              <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
              {t('dialog.createTrigger')}
            </Button>
          )
        }
      />
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>
            {isEdit ? t('dialog.editTitle') : t('dialog.createTitle')}
          </SheetTitle>
          <SheetDescription>{t('description')}</SheetDescription>
        </SheetHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4 px-4 pb-4"
        >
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
            <JobHttpFields
              control={control}
              register={register}
              formState={formState}
            />
          ) : (
            <Field>
              <FieldLabel htmlFor="job-command">
                {t('dialog.command')}
              </FieldLabel>
              <Input
                id="job-command"
                placeholder={t('dialog.commandPlaceholder')}
                {...register('command')}
              />
              <FieldDescription>{t('dialog.commandHint')}</FieldDescription>
              <FieldError
                errors={[
                  formState.errors.command && {
                    message: t('dialog.commandRequired'),
                  },
                ]}
              />
            </Field>
          )}

          <JobChainField jobs={jobs} task={task} field={register('afterJob')} />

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
                <Input id="job-timezone" {...register('timezone')} />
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
            <p className="text-sm text-destructive">
              {jobErrorMessage(mutation.error, t('accessRule'))}
            </p>
          ) : null}

          <SheetFooter>
            <Button type="submit" disabled={mutation.isPending}>
              {mutation.isPending
                ? isEdit
                  ? t('dialog.saving')
                  : t('dialog.creating')
                : isEdit
                  ? t('dialog.save')
                  : t('dialog.create')}
            </Button>
          </SheetFooter>
        </form>
        {isEdit && open ? (
          <Suspense fallback={null}>
            <JobGuardsSection appName={appName} task={task} />
          </Suspense>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}
