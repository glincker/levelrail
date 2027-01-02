import { useState } from 'react'
import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { LoadError } from '@/components/LoadError'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  useRestoreSchedule,
  useSaveRestoreSchedule,
  type RestoreSchedule,
} from '../../queries/projectRestorePoints'

// Presets map to the same cron form backup schedules use.
const PRESETS = [
  { id: 'hourly', cron: '0 * * * *' },
  { id: 'daily', cron: '0 3 * * *' },
  { id: 'weekly', cron: '0 3 * * 0' },
] as const

function Editor({
  projectId,
  current,
}: Readonly<{ projectId: string; current: RestoreSchedule }>) {
  const { t } = useTranslation('projectRestorePoints')
  const save = useSaveRestoreSchedule(projectId)
  const known = PRESETS.some((p) => p.cron === current.cron)
  const [enabled, setEnabled] = useState(current.enabled)
  const [cron, setCron] = useState(current.cron || PRESETS[1].cron)
  const [keep, setKeep] = useState(current.keep || 7)
  const failed = current.last_status === 'failed'

  return (
    <div className="space-y-2 rounded-md border border-border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <ClockGlassIcon className="size-4" aria-hidden="true" />
        <span className="text-sm font-medium">{t('schedule.title')}</span>
        <Switch
          size="sm"
          checked={enabled}
          onCheckedChange={setEnabled}
          aria-label={t('schedule.enabled')}
        />
        <NativeSelect
          value={cron}
          onChange={(e) => setCron(e.target.value)}
          aria-label={t('schedule.interval')}
        >
          {PRESETS.map((p) => (
            <option key={p.id} value={p.cron}>
              {t(`schedule.preset.${p.id}`)}
            </option>
          ))}
          {known ? null : <option value={cron}>{cron}</option>}
        </NativeSelect>
        <label className="flex items-center gap-1 text-xs text-muted-foreground">
          {t('schedule.keep')}
          <input
            type="number"
            min={1}
            value={keep}
            onChange={(e) => setKeep(Number(e.target.value))}
            className="h-8 w-16 rounded-md border border-input bg-transparent px-2 text-sm text-foreground"
          />
        </label>
        <Button
          size="sm"
          disabled={save.isPending || keep < 1}
          onClick={() => save.mutate({ enabled, cron, keep })}
        >
          {t('schedule.save')}
        </Button>
      </div>
      {current.enabled && current.next_run_at ? (
        <p className="text-xs text-muted-foreground">
          {t('schedule.next', {
            when: formatDateTime(current.next_run_at),
          })}
        </p>
      ) : null}
      {failed && current.last_error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {t('schedule.lastFailed', { error: current.last_error })}
        </p>
      ) : null}
      {save.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {save.error.message}
        </p>
      ) : null}
    </div>
  )
}

export function RestoreScheduleRow({
  projectId,
}: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('projectRestorePoints')
  const q = useRestoreSchedule(projectId)
  if (!q.data) {
    if (!q.error || isHiddenError(q.error)) return null
    return (
      <LoadError
        title={t('schedule.title')}
        error={q.error}
        onRetry={() => void q.refetch()}
      />
    )
  }
  const d = q.data
  // Re-key on the saved values so the form resets after a successful save.
  return (
    <Editor
      key={`${d.enabled}|${d.cron}|${d.keep}`}
      projectId={projectId}
      current={d}
    />
  )
}

// ref: 921ba140b3d9
