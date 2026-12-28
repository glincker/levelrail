import {
  useFieldArray,
  type Control,
  type FormState,
  type UseFormRegister,
} from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { HealthFormValues } from './ProbeFields'

// Name and value rows for the extra headers of an HTTP probe.
export function ProbeHeaderFields({
  fieldPrefix,
  control,
  register,
  formState,
}: {
  fieldPrefix: keyof HealthFormValues
  control: Control<HealthFormValues>
  register: UseFormRegister<HealthFormValues>
  formState: FormState<HealthFormValues>
}) {
  const { t } = useTranslation('deploys', { keyPrefix: 'probeForm' })
  const { fields, append, remove } = useFieldArray({
    control,
    name: `${fieldPrefix}.headers`,
  })
  const errors = formState.errors[fieldPrefix]?.headers

  return (
    <Field>
      <FieldLabel>{t('headers')}</FieldLabel>
      {fields.map((field, i) => {
        const code = errors?.[i]?.name?.message as
          'name' | 'refused' | 'duplicate' | 'value' | undefined
        return (
          <div key={field.id} className="space-y-1">
            <div className="flex items-center gap-2">
              <Input
                {...register(`${fieldPrefix}.headers.${i}.name`)}
                aria-label={t('headerName')}
                aria-invalid={code ? true : undefined}
                className="font-mono"
                placeholder="X-Forwarded-Proto"
              />
              <Input
                {...register(`${fieldPrefix}.headers.${i}.value`)}
                aria-label={t('headerValue')}
                className="font-mono"
                placeholder="https"
              />
              <Button
                type="button"
                size="xs"
                variant="outline"
                aria-label={t('removeHeader', { n: i + 1 })}
                onClick={() => {
                  remove(i)
                }}
              >
                &times;
              </Button>
            </div>
            {code ? (
              <FieldError errors={[{ message: t(`headerError.${code}`) }]} />
            ) : null}
          </div>
        )
      })}
      <Button
        type="button"
        size="xs"
        variant="outline"
        className="w-fit"
        onClick={() => {
          append({ name: '', value: '' })
        }}
      >
        {t('addHeader')}
      </Button>
      <FieldDescription>{t('headersHelp')}</FieldDescription>
    </Field>
  )
}

// ref: 98b224889328
