import { useEffect, useState } from 'react'
import { useInstanceZone } from '@/hooks/useInstanceZone'
import { ZoneInput } from './schedule/ZoneInput'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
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
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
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
import type { ScheduledTask } from '../types/scheduledTasks'
import {
  defaultSparkValues,
  driverHeapMb,
  sparkJobSchema,
  toSparkRequest,
  type SparkJobFormValues,
  type SparkSettings,
} from '../lib/sparkJob'
import { toCron } from '../lib/cronSchedule'
import { jobErrorMessage } from '../lib/jobAccess'
import { CronScheduleFields } from './CronScheduleFields'
import { CronPreview } from './CronPreview'
import { SparkTerm } from './SparkTerm'

// SparkJobDialog creates or edits a Spark job: the spark block is write-only,
// so an edit asks for the job file again and keeps name and schedule.
export function SparkJobDialog({
  appName,
  task,
  settings,
}: {
  appName: string
  task?: ScheduledTask
  settings: SparkSettings
}) {
  const { t } = useTranslation('jobs')
  const [open, setOpen] = useState(false)
  const isEdit = task !== undefined
  const createTask = useCreateScheduledTask(appName)
  const updateTask = useUpdateScheduledTask(appName)
  const mutation = isEdit ? updateTask : createTask
  const instanceZone = useInstanceZone(open && !isEdit)
  const initial = defaultSparkValues(task, settings)
  const defaultValues = isEdit
    ? initial
    : { ...initial, timezone: instanceZone }
  const { control, register, handleSubmit, formState, reset, watch, setValue } =
    useForm<SparkJobFormValues>({
      resolver: zodResolver(sparkJobSchema),
      defaultValues,
    })
  // The zone arrives after the form opens; a typed one stays.
  const zoneEdited = formState.dirtyFields.timezone === true
  useEffect(() => {
    if (open && !isEdit && !zoneEdited) setValue('timezone', instanceZone)
  }, [open, isEdit, zoneEdited, instanceZone, setValue])
  const resources = watch('resources')
  const memory = Number(watch('memoryMb') || settings.memoryMb)
  const cron = toCron({
    frequency: watch('frequency'),
    time: watch('time'),
    weekday: watch('weekday'),
    customCron: watch('customCron'),
  })

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset(defaultValues)
      mutation.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    const req = toSparkRequest(values)
    const onSuccess = () => {
      handleOpenChange(false)
      toast.add({
        title: isEdit ? t('dialog.updated') : t('dialog.created'),
        type: 'success',
      })
    }
    if (isEdit) updateTask.mutate({ id: task.id, req }, { onSuccess })
    else createTask.mutate(req, { onSuccess })
  })

  return (
    <Sheet open={open} onOpenChange={handleOpenChange}>
      <SheetTrigger
        render={
          isEdit ? (
            <Button variant="outline" size="sm">
              <PencilGlassIcon className="size-5" aria-hidden="true" />
              {t('dialog.edit')}
            </Button>
          ) : (
            <Button size="sm">
              <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
              {t('spark.create')}
            </Button>
          )
        }
      />
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>
            {isEdit ? t('spark.editTitle') : t('spark.createTitle')}
          </SheetTitle>
          <SheetDescription>{t('spark.dialogHint')}</SheetDescription>
        </SheetHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4 px-4 pb-4"
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="spark-name">{t('dialog.name')}</FieldLabel>
              <Input id="spark-name" readOnly={isEdit} {...register('name')} />
              <FieldError
                errors={[
                  formState.errors.name && {
                    message: t('dialog.nameInvalid'),
                  },
                ]}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="spark-master">
                <SparkTerm term="master">{t('spark.cores')}</SparkTerm>
              </FieldLabel>
              <Input
                id="spark-master"
                placeholder="local[2]"
                {...register('master')}
              />
              <FieldError
                errors={[
                  formState.errors.master && {
                    message: t('spark.masterInvalid'),
                  },
                ]}
              />
            </Field>
          </div>

          <Field>
            <FieldLabel htmlFor="spark-app">
              {t('spark.application')}
            </FieldLabel>
            <Input
              id="spark-app"
              placeholder="/opt/spark/work-dir/jobs/wordcount.py"
              {...register('application')}
            />
            <FieldDescription>{t('spark.applicationHint')}</FieldDescription>
            <FieldError
              errors={[
                formState.errors.application && {
                  message: t('spark.applicationInvalid'),
                },
              ]}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="spark-args">{t('spark.args')}</FieldLabel>
            <Textarea id="spark-args" rows={2} {...register('args')} />
            <FieldDescription>{t('spark.argsHint')}</FieldDescription>
          </Field>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="spark-resources">
                {t('spark.resources')}
              </FieldLabel>
              <Controller
                control={control}
                name="resources"
                render={({ field }) => (
                  <Select<string>
                    value={field.value}
                    onValueChange={(value) => {
                      field.onChange(value ?? 'defaults')
                    }}
                  >
                    <SelectTrigger id="spark-resources" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="defaults">
                        {t('spark.preset.defaults')}
                      </SelectItem>
                      <SelectItem value="custom">
                        {t('spark.preset.custom')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>
            <p className="self-end pb-2 text-xs text-muted-foreground">
              {t('spark.presetSummary', {
                memory: settings.memoryMb,
                heap: driverHeapMb(settings.memoryMb, settings.driverPercent),
                timeout: settings.timeoutSeconds,
              })}
            </p>
          </div>

          {resources === 'custom' ? (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="spark-memory">
                  <SparkTerm term="memory">{t('spark.memory')}</SparkTerm>
                </FieldLabel>
                <Input
                  id="spark-memory"
                  inputMode="numeric"
                  {...register('memoryMb')}
                />
                <FieldDescription>
                  {t('spark.heapHint', {
                    heap: driverHeapMb(memory, settings.driverPercent),
                    percent: settings.driverPercent,
                  })}
                </FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="spark-timeout">
                  {t('spark.timeout')}
                </FieldLabel>
                <Input
                  id="spark-timeout"
                  inputMode="numeric"
                  {...register('timeoutSeconds')}
                />
              </Field>
            </div>
          ) : null}

          <CronScheduleFields<SparkJobFormValues>
            idPrefix="spark-schedule"
            control={control}
            register={register}
            formState={formState}
            frequency={watch('frequency')}
          />
          <Field>
            <FieldLabel htmlFor="spark-timezone">
              {t('dialog.timezone')}
            </FieldLabel>
            <ZoneInput id="spark-timezone" {...register('timezone')} />
          </Field>
          <CronPreview cron={cron} timezone={watch('timezone')} />

          <Field orientation="horizontal">
            <Controller
              control={control}
              name="enabled"
              render={({ field }) => (
                <Switch
                  id="spark-enabled"
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
            <FieldLabel htmlFor="spark-enabled">
              {t('dialog.enabled')}
            </FieldLabel>
          </Field>

          {mutation.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {jobErrorMessage(mutation.error, t('accessRule'))}
            </p>
          ) : null}

          <SheetFooter>
            <Button type="submit" disabled={mutation.isPending}>
              {isEdit ? t('dialog.save') : t('dialog.create')}
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  )
}
