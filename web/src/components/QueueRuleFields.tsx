import { useTranslation } from 'react-i18next'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { DurationInput } from '@/components/ui/duration-input'
import { QueuePicker } from './queues/QueuePicker'

export function QueueRuleFields({
  idPrefix,
  appName,
  kind,
  metric,
  forDuration,
  threshold,
  errors,
  onMetric,
  onForDuration,
  onThreshold,
}: Readonly<{
  idPrefix: string
  appName: string
  kind: 'queue_backlog' | 'queue_failures'
  metric: string
  forDuration: string
  threshold: string
  errors: {
    metric?: { message?: string }
    threshold?: { message?: string }
    forDuration?: { message?: string }
  }
  onMetric: (v: string) => void
  onForDuration: (v: string) => void
  onThreshold: (v: string) => void
}>) {
  const { t } = useTranslation('appQueues')
  return (
    <>
      <Field>
        <QueuePicker
          appName={appName}
          id={`${idPrefix}-queue`}
          value={metric}
          onChange={onMetric}
        />
        <FieldError errors={[errors.metric]} />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-queue-threshold`}>
          {t(`alert.${kind}.threshold`)}
        </FieldLabel>
        <Input
          id={`${idPrefix}-queue-threshold`}
          type="number"
          min="0"
          step="1"
          value={threshold}
          onChange={(e) => {
            onThreshold(e.target.value)
          }}
        />
        <FieldError errors={[errors.threshold]} />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-queue-for`}>
          {t(`alert.${kind}.duration`)}
        </FieldLabel>
        <DurationInput
          id={`${idPrefix}-queue-for`}
          value={forDuration}
          onChange={onForDuration}
        />
        <FieldError errors={[errors.forDuration]} />
      </Field>
    </>
  )
}

// ref: a72765e3c40a
