import { useTranslation } from 'react-i18next'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import type { ScheduledTask } from '../types/scheduledTasks'
import type { UseFormRegisterReturn } from 'react-hook-form'

export function JobChainField({
  jobs,
  task,
  field,
}: {
  jobs: ScheduledTask[]
  task?: ScheduledTask
  field: UseFormRegisterReturn
}) {
  const { t } = useTranslation('jobs')
  const others = jobs.filter((j) => j.id !== task?.id)
  const current = task?.after_job
  const missing = current && !others.some((j) => j.id === current)
  if (others.length === 0 && !current) return null

  return (
    <Field>
      <FieldLabel htmlFor="job-after">{t('chain.label')}</FieldLabel>
      <NativeSelect
        id="job-after"
        className="w-full"
        aria-describedby="job-after-hint"
        {...field}
      >
        <option value="">{t('chain.none')}</option>
        {missing ? (
          <option value={current}>{task?.after_job_name || current}</option>
        ) : null}
        {others.map((j) => (
          <option key={j.id} value={j.id}>
            {j.name || j.command.join(' ') || j.id}
          </option>
        ))}
      </NativeSelect>
      <FieldDescription id="job-after-hint">{t('chain.hint')}</FieldDescription>
    </Field>
  )
}

// ref: bd677f27a64e
