import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import type { ScheduledTask } from '../types/scheduledTasks'
import { type HeartbeatValues, heartbeatIncomplete } from './jobHeartbeat'

export function JobHeartbeatFields({
  task,
  value,
  onChange,
  showError,
}: {
  task?: ScheduledTask
  value: HeartbeatValues
  onChange: (next: HeartbeatValues) => void
  showError: boolean
}) {
  const t = useUntypedNamespaceT('jobs')
  const configured = task?.heartbeat_configured === true

  return (
    <>
      <Field>
        <FieldLabel htmlFor="job-heartbeat-url">
          {t('dialog.heartbeat.url')}
        </FieldLabel>
        <Input
          id="job-heartbeat-url"
          type="url"
          autoComplete="off"
          spellCheck={false}
          value={value.url}
          disabled={value.clear}
          onChange={(e) => onChange({ ...value, url: e.target.value })}
        />
        <FieldDescription>
          {configured
            ? t('dialog.heartbeat.configured', {
                host: task.heartbeat_host ?? '',
              })
            : t('dialog.heartbeat.hint')}
        </FieldDescription>
        <FieldError
          errors={[
            showError && heartbeatIncomplete(value)
              ? { message: t('dialog.heartbeat.urlRequired') }
              : undefined,
          ]}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor="job-heartbeat-fail-url">
          {t('dialog.heartbeat.failUrl')}
        </FieldLabel>
        <Input
          id="job-heartbeat-fail-url"
          type="url"
          autoComplete="off"
          spellCheck={false}
          value={value.failUrl}
          disabled={value.clear}
          onChange={(e) => onChange({ ...value, failUrl: e.target.value })}
        />
        <FieldDescription>{t('dialog.heartbeat.failHint')}</FieldDescription>
      </Field>
      {configured ? (
        <Field orientation="horizontal">
          <Switch
            id="job-heartbeat-clear"
            checked={value.clear}
            onCheckedChange={(clear) => onChange({ ...value, clear })}
          />
          <FieldLabel htmlFor="job-heartbeat-clear">
            {t('dialog.heartbeat.clear')}
          </FieldLabel>
        </Field>
      ) : null}
    </>
  )
}

// ref: f866dec00099
