import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useAppListOptional } from '../../queries/apps'
import { useDatabases } from '../../queries/databases'
import { useSleepScheduleActions } from '../../queries/sleepSchedules'

// Starting points only, both cron fields stay editable.
const PRESETS = {
  nights: { sleep: '0 20 * * *', wake: '0 7 * * *' },
  weekends: { sleep: '0 20 * * 5', wake: '0 7 * * 1' },
} as const

type Preset = keyof typeof PRESETS

function Targets({
  legend,
  names,
  picked,
  onToggle,
}: {
  legend: string
  names: string[]
  picked: string[]
  onToggle: (name: string) => void
}) {
  if (names.length === 0) return null
  return (
    <fieldset className="min-w-0 flex-1">
      <legend className="text-xs text-muted-foreground">{legend}</legend>
      <div className="flex max-h-24 flex-wrap gap-x-3 gap-y-1 overflow-auto py-1">
        {names.map((name) => (
          <label key={name} className="flex items-center gap-1.5 text-sm">
            <input
              type="checkbox"
              className="size-4 accent-primary"
              checked={picked.includes(name)}
              onChange={() => {
                onToggle(name)
              }}
            />
            {name}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

const toggle = (list: string[], name: string) =>
  list.includes(name) ? list.filter((n) => n !== name) : [...list, name]

export function SleepScheduleForm() {
  const { t } = useTranslation('sleepSchedules')
  const zonesId = useId()
  const appList = useAppListOptional()
  const databaseList = useDatabases()
  const { create } = useSleepScheduleActions()
  const [preset, setPreset] = useState<Preset>('nights')
  const [name, setName] = useState<string | null>(null)
  const [sleepCron, setSleepCron] = useState<string>(PRESETS.nights.sleep)
  const [wakeCron, setWakeCron] = useState<string>(PRESETS.nights.wake)
  const [timezone, setTimezone] = useState(
    () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  )
  const [apps, setApps] = useState<string[]>([])
  const [databases, setDatabases] = useState<string[]>([])
  const effectiveName = name ?? preset
  const incomplete =
    !effectiveName.trim() ||
    (!sleepCron.trim() && !wakeCron.trim()) ||
    apps.length + databases.length === 0

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (incomplete) return
    create.mutate(
      {
        name: effectiveName.trim(),
        timezone: timezone.trim(),
        sleep_cron: sleepCron.trim(),
        wake_cron: wakeCron.trim(),
        apps,
        databases,
        enabled: true,
      },
      {
        onSuccess: () => {
          setName(null)
          setApps([])
          setDatabases([])
        },
      },
    )
  }

  const field = 'flex flex-col gap-1 text-xs text-muted-foreground'
  return (
    <form
      aria-label={t('form.label')}
      onSubmit={submit}
      className="space-y-2 border-t border-border pt-3"
    >
      <div className="flex flex-wrap items-end gap-2">
        <label className={field}>
          {t('form.preset')}
          <NativeSelect
            value={preset}
            onChange={(e) => {
              const next = e.target.value as Preset
              setPreset(next)
              setSleepCron(PRESETS[next].sleep)
              setWakeCron(PRESETS[next].wake)
            }}
          >
            <option value="nights">{t('preset.nights')}</option>
            <option value="weekends">{t('preset.weekends')}</option>
          </NativeSelect>
        </label>
        <label className={field}>
          {t('form.name')}
          <Input
            value={effectiveName}
            maxLength={64}
            className="h-8 w-36"
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </label>
        <label className={field}>
          {t('form.sleepCron')}
          <Input
            value={sleepCron}
            className="h-8 w-32 font-mono"
            onChange={(e) => {
              setSleepCron(e.target.value)
            }}
          />
        </label>
        <label className={field}>
          {t('form.wakeCron')}
          <Input
            value={wakeCron}
            className="h-8 w-32 font-mono"
            onChange={(e) => {
              setWakeCron(e.target.value)
            }}
          />
        </label>
        <label className={field}>
          {t('form.timezone')}
          <Input
            value={timezone}
            list={zonesId}
            className="h-8 w-44"
            onChange={(e) => {
              setTimezone(e.target.value)
            }}
          />
          <datalist id={zonesId}>
            {['UTC', ...Intl.supportedValuesOf('timeZone')].map((zone) => (
              <option key={zone} value={zone} />
            ))}
          </datalist>
        </label>
      </div>
      <div className="flex flex-wrap items-end gap-4">
        <Targets
          legend={t('form.apps')}
          names={(appList.data ?? []).map((a) => a.name)}
          picked={apps}
          onToggle={(n) => {
            setApps((cur) => toggle(cur, n))
          }}
        />
        <Targets
          legend={t('form.databases')}
          names={(databaseList.data ?? []).map((d) => d.name)}
          picked={databases}
          onToggle={(n) => {
            setDatabases((cur) => toggle(cur, n))
          }}
        />
        <Button
          type="submit"
          size="sm"
          disabled={incomplete || create.isPending}
        >
          {t('form.create')}
        </Button>
      </div>
      {create.error ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: ab4edd000aa2
