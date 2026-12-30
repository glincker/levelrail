import {
  Controller,
  useController,
  useWatch,
  type Control,
} from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { appDetailQueryOptions } from '../queries/apps'
import { linkedDatabases } from './overview/wiringModel'
import { DB_SIZE_METRIC_PREFIX } from '@/lib/alertRulePresets'

export interface ThresholdDatabaseShape {
  metric: string
  thresholdDatabase?: string
}

// Radix Select has no empty value.
const APP_SCOPE = '-'

/** Which linked database a threshold rule watches; shown for db_ metrics. */
export function ThresholdDatabaseField({
  idPrefix,
  appName,
  control,
}: {
  idPrefix: string
  appName: string
  control: Control<ThresholdDatabaseShape>
}) {
  const { t } = useTranslation('observability')
  const { field: metricField } = useController({ control, name: 'metric' })
  const metric = metricField.value
  // A size series belongs to one database, so it has no app-wide scope.
  const sizeMetric = metric.startsWith(DB_SIZE_METRIC_PREFIX)
  const selected = useWatch({ control, name: 'thresholdDatabase' })
  const visible = metric.startsWith('db_') || !!selected
  const app = useQuery({
    ...appDetailQueryOptions(appName),
    enabled: visible,
  })
  if (!visible) return null
  const names = app.data ? linkedDatabases(app.data) : []
  // A saved database that is no longer linked stays selectable.
  if (selected && !names.includes(selected)) names.push(selected)
  return (
    <Field>
      <FieldLabel htmlFor={`${idPrefix}-scope`}>
        {t('databaseRule.scope')}
      </FieldLabel>
      <Controller
        control={control}
        name="thresholdDatabase"
        render={({ field }) => (
          <Select
            value={field.value || APP_SCOPE}
            onValueChange={(v) => {
              field.onChange(v === APP_SCOPE ? '' : v)
              if (sizeMetric) metricField.onChange(DB_SIZE_METRIC_PREFIX + v)
            }}
          >
            <SelectTrigger id={`${idPrefix}-scope`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {sizeMetric ? null : (
                <SelectItem value={APP_SCOPE}>
                  {t('databaseRule.scopeApp')}
                </SelectItem>
              )}
              {names.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      />
      <FieldDescription>{t('databaseRule.scopeHint')}</FieldDescription>
    </Field>
  )
}

// ref: db62d9acb654
