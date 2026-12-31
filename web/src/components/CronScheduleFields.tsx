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
import { weekdayLabel, type CronFieldsValues } from '../lib/cronSchedule'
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
  const { t: tp } = useTranslation('panelCopy', { useSuspense: false })
  const { t } = useTranslation('backups', { useSuspense: false })
  const { t: tShared, i18n } = useTranslation('uiShared', {
    useSuspense: false,
  })
  const [blurred, setBlurred] = useState(false)
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-frequency`}>
          {tp('more.frequency')}
        </FieldLabel>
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
                <SelectItem value="daily">{tShared('cron.daily')}</SelectItem>
                <SelectItem value="weekly">{tShared('cron.weekly')}</SelectItem>
                <SelectItem value="custom">{tShared('cron.custom')}</SelectItem>
              </SelectContent>
            </Select>
          )}
        />
      </Field>

      {frequency === 'weekly' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-weekday`}>
            {tShared('cron.weekday')}
          </FieldLabel>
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
                  {Array.from({ length: 7 }, (_, day) => String(day)).map(
                    (value) => (
                      <SelectItem key={value} value={value}>
                        {weekdayLabel(Number(value), i18n.language)}
                      </SelectItem>
                    ),
                  )}
                </SelectContent>
              </Select>
            )}
          />
        </Field>
      ) : null}

      {frequency !== 'custom' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-time`}>
            {tShared('cron.time')}
          </FieldLabel>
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
          <FieldLabel htmlFor={`${idPrefix}-cron`}>
            {tShared('cron.expression')}
          </FieldLabel>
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
            {tp('more.cronHelp')} {t('scheduleWords.hint')}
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
