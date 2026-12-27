import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useAppRestartSchedule,
  useClearAppRestartSchedule,
  useSetAppRestartSchedule,
} from '../queries/appRestartSchedule'
import { formatDateTime } from '@/lib/formatDate'
import { isValidTimeZone, parseCron } from '../lib/cronNext'
import { cronWords } from '../lib/cronWords'
import { CronPreview } from './CronPreview'
import { useInstanceZone } from '@/hooks/useInstanceZone'
import { ZoneInput } from './schedule/ZoneInput'

const PRESETS = [
  { id: 'daily', cron: '0 3 * * *' },
  { id: 'weekly', cron: '0 3 * * 0' },
  { id: 'halfDay', cron: '0 */12 * * *' },
] as const

// The server also takes "@every <duration>", which the cron parser rejects.
const EVERY = /^@every\s+(\d+(\.\d+)?(ns|us|ms|s|m|h))+$/

// Periodic restart to cap slow memory leaks; the server enforces the floor.
export function AppRestartScheduleCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appRestartSchedule')
  const { t: tJobs, i18n } = useTranslation('jobs')
  const id = useId()
  const current = useAppRestartSchedule(appName)
  const save = useSetAppRestartSchedule(appName)
  const clear = useClearAppRestartSchedule(appName)
  const data = current.data
  const sched = data?.schedule
  const words = sched ? cronWords(sched.schedule, i18n.language) : null
  const instanceZone = useInstanceZone(current.isSuccess && !sched)
  // null means untouched, so the saved values show once they load.
  const [exprDraft, setExpr] = useState<string | null>(null)
  const [zoneDraft, setZone] = useState<string | null>(null)
  const expr = exprDraft ?? sched?.schedule ?? ''
  const zone = zoneDraft ?? sched?.timezone ?? instanceZone
  const every = EVERY.test(expr.trim())
  const valid =
    (every || parseCron(expr) !== null) && isValidTimeZone(zone.trim() || 'UTC')
  const changed =
    !sched || expr.trim() !== sched.schedule || zone.trim() !== sched.timezone
  const reset = () => {
    setExpr(null)
    setZone(null)
  }

  const onError = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })
  const onSave = () =>
    save.mutate(
      { schedule: expr.trim(), timezone: zone.trim() },
      {
        onSuccess: () => {
          reset()
          toast.add({ title: t('saved'), type: 'success' })
        },
        onError,
      },
    )
  const onClear = () =>
    clear.mutate(undefined, {
      onSuccess: () => {
        reset()
        toast.add({ title: t('cleared'), type: 'success' })
      },
      onError,
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>
          {t('description', { min: data?.min_interval ?? '1h0m0s' })}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {sched ? (
          <div className="flex flex-wrap items-center gap-3">
            <p className="text-sm">
              {words ? (
                <span className="block font-medium">
                  {tJobs(`cronWords.${words.key}`, words.values)}
                </span>
              ) : null}
              {t('current', {
                schedule: sched.schedule,
                zone: sched.timezone,
                next: formatDateTime(new Date(sched.next_run_at)),
              })}
            </p>
            <Button
              variant="outline"
              size="sm"
              disabled={clear.isPending}
              onClick={onClear}
            >
              {t('clear')}
            </Button>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{t('none')}</p>
        )}
        {sched?.last_status ? (
          <p className="text-sm text-muted-foreground">
            {t(`last.${sched.last_status}`, {
              at: sched.last_run_at
                ? formatDateTime(new Date(sched.last_run_at))
                : '',
              reason: sched.last_reason ?? '',
            })}
          </p>
        ) : null}
        <div
          role="group"
          aria-label={t('presets.label')}
          className="flex flex-wrap gap-2"
        >
          {PRESETS.map((preset) => (
            <Button
              key={preset.id}
              type="button"
              variant="outline"
              size="sm"
              aria-pressed={expr.trim() === preset.cron}
              onClick={() => setExpr(preset.cron)}
            >
              {t(`presets.${preset.id}`)}
            </Button>
          ))}
        </div>
        <div className="flex flex-wrap items-end gap-3">
          <div className="flex flex-col gap-1">
            <label htmlFor={`${id}-expr`} className="text-sm font-medium">
              {t('scheduleLabel')}
            </label>
            <Input
              id={`${id}-expr`}
              className="w-56 font-mono"
              placeholder="0 3 * * *"
              value={expr}
              onChange={(e) => setExpr(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1">
            <label htmlFor={`${id}-zone`} className="text-sm font-medium">
              {t('timezoneLabel')}
            </label>
            <ZoneInput
              id={`${id}-zone`}
              className="w-48"
              value={zone}
              onChange={(e) => setZone(e.target.value)}
            />
          </div>
          <Button
            disabled={!valid || !changed || save.isPending}
            onClick={onSave}
          >
            {t('save')}
          </Button>
        </div>
        {expr.trim() !== '' && !every ? (
          <CronPreview cron={expr} timezone={zone} />
        ) : null}
        <p className="text-xs text-muted-foreground">{t('hint')}</p>
      </CardContent>
    </Card>
  )
}

export default AppRestartScheduleCard
