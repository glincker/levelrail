import { useState } from 'react'
import type {
  Control,
  FieldValues,
  FormState,
  UseFormRegister,
} from 'react-hook-form'
import { Controller } from 'react-hook-form'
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
import { useTranslation } from 'react-i18next'
import { WEEKDAY_LABEL, type CronFieldsValues } from '../lib/cronSchedule'
import { scheduleToCron } from '../lib/scheduleWords'
import { CronWordsOffer } from './schedule/CronWordsOffer'

// The frequency/time/weekday/custom-cron builder fields, extracted out of
// BackupScheduleFormView so ScheduledTaskDialog can present the exact same
// daily/weekly/custom-cron UI over lib/cronSchedule.ts's grammar without a
// second copy of this markup.
export function CronScheduleFields<T extends FieldValues & CronFieldsValues>({
  idPrefix,
  control,
  register,
  formState,
  frequency,
  timezone,
}: {
  idPrefix: string
  control: Control<T>
  register: UseFormRegister<T>
  formState: FormState<T>
  frequency: CronFieldsValues['frequency']
  /** Set by forms that know their zone; enables a run preview for typed words. */
  timezone?: string
}) {
  const { t } = useTranslation('backups', { useSuspense: false })
  const [blurred, setBlurred] = useState(false)
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-frequency`}>Frequency</FieldLabel>
        <Controller
          control={control}
          name={'frequency' as never}
          render={({ field }) => (
            <Select<string>
              value={field.value}
              onValueChange={(value: string | null) => {
                field.onChange(value ?? 'daily')
              }}
            >
              <SelectTrigger id={`${idPrefix}-frequency`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="daily">Daily</SelectItem>
                <SelectItem value="weekly">Weekly</SelectItem>
                <SelectItem value="custom">Custom cron expression</SelectItem>
              </SelectContent>
            </Select>
          )}
        />
      </Field>

      {frequency === 'weekly' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-weekday`}>Day of week</FieldLabel>
          <Controller
            control={control}
            name={'weekday' as never}
            render={({ field }) => (
              <Select<string>
                value={field.value}
                onValueChange={(value: string | null) => {
                  field.onChange(value ?? '0')
                }}
              >
                <SelectTrigger id={`${idPrefix}-weekday`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(WEEKDAY_LABEL).map(([value, label]) => (
                    <SelectItem key={value} value={value}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </Field>
      ) : null}

      {frequency !== 'custom' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-time`}>Time</FieldLabel>
          <Input
            id={`${idPrefix}-time`}
            type="time"
            {...register('time' as never)}
          />
          <FieldError
            errors={[formState.errors.time as { message?: string } | undefined]}
          />
        </Field>
      ) : (
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor={`${idPrefix}-cron`}>Cron expression</FieldLabel>
          <Controller
            control={control}
            name={'customCron' as never}
            render={({ field }) => {
              const text = (field.value as string | undefined) ?? ''
              return (
                <>
                  <Input
                    id={`${idPrefix}-cron`}
                    placeholder="0 3 * * *"
                    className="font-mono"
                    {...field}
                    value={text}
                    onFocus={() => {
                      setBlurred(false)
                    }}
                    onBlur={() => {
                      setBlurred(true)
                      field.onBlur()
                    }}
                    onKeyDown={(e) => {
                      const words = scheduleToCron(text)
                      if (e.key !== 'Enter' || words.type !== 'cron') return
                      e.preventDefault()
                      field.onChange(words.cron)
                    }}
                  />
                  <CronWordsOffer
                    text={text}
                    blurred={blurred}
                    timezone={timezone}
                    onUse={field.onChange}
                  />
                </>
              )
            }}
          />
          <FieldDescription>
            Standard 5-field cron: minute hour day-of-month month day-of-week.{' '}
            {t('scheduleWords.hint')}
          </FieldDescription>
          <FieldError
            errors={[
              formState.errors.customCron as { message?: string } | undefined,
            ]}
          />
        </Field>
      )}
    </>
  )
}
