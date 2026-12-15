import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { isValidTimeZone, nextRuns, parseCron } from '../../lib/cronNext'
import {
  useSleepScheduleActions,
  type SleepSchedule,
} from '../../queries/sleepSchedules'
import { PresetCards, type PresetCard } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { TimezoneChip } from '../schedule/TimezoneChip'
import { WeekHourGrid } from '../schedule/WeekHourGrid'
import { dayBar, describeCron, weekGrid } from '../schedule/scheduleGrid'
import { SleepTargetPicker } from './SleepTargetPicker'
import { SLEEP_PRESETS, presetFor, savedHours } from './sleepPresets'

const RUNS = 5

function CronField({
  label,
  value,
  onChange,
}: {
  label: string
  value: string
  onChange: (v: string) => void
}) {
  const t = useUntypedNamespaceT('sleepSchedules')
  const { i18n } = useTranslation()
  const empty = !value.trim()
  const invalid = !empty && !parseCron(value)
  const human = describeCron(value, i18n.language)
  const line = empty
    ? t('adv.skip')
    : invalid
      ? t('adv.invalid')
      : human.kind === 'daily'
        ? t('adv.daily', { time: human.time })
        : human.kind === 'days'
          ? t('adv.days', { days: human.days, time: human.time })
          : t('adv.custom')
  return (
    <label className="flex flex-col gap-1 text-xs text-muted-foreground">
      {label}
      <Input
        value={value}
        aria-invalid={invalid}
        className="h-8 w-40 font-mono"
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      <span
        role={invalid ? 'alert' : undefined}
        className={invalid ? 'text-destructive' : ''}
      >
        {line}
      </span>
      <span>{t('adv.help')}</span>
    </label>
  )
}

/** SleepScheduleEditor is the preset-first create form; Advanced exposes raw cron, name and timezone. */
export default function SleepScheduleEditor({
  template,
}: {
  template?: SleepSchedule
}) {
  const t = useUntypedNamespaceT('sleepSchedules')
  const { i18n } = useTranslation()
  const { create } = useSleepScheduleActions()
  const start = SLEEP_PRESETS[0]
  const [sleepCron, setSleepCron] = useState(
    template?.sleep_cron ?? start?.sleep ?? '',
  )
  const [wakeCron, setWakeCron] = useState(
    template?.wake_cron ?? start?.wake ?? '',
  )
  const [name, setName] = useState<string | null>(
    template ? `${template.name} copy` : null,
  )
  const [timezone, setTimezone] = useState(
    () =>
      template?.timezone ??
      (Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'),
  )
  const [apps, setApps] = useState<string[]>(template?.apps ?? [])
  const [databases, setDatabases] = useState<string[]>(
    template?.databases ?? [],
  )
  const [advanced, setAdvanced] = useState(false)
  const [showRuns, setShowRuns] = useState(false)
  const [now] = useState(() => Date.now())

  const preset = presetFor(sleepCron, wakeCron)
  const presetLabel = t(`preset.${preset}`)
  const effectiveName = name ?? presetLabel
  const grid = weekGrid(sleepCron, wakeCron)
  const sleepOk = !sleepCron.trim() || parseCron(sleepCron) !== null
  const wakeOk = !wakeCron.trim() || parseCron(wakeCron) !== null
  const incomplete =
    !effectiveName.trim() ||
    (!sleepCron.trim() && !wakeCron.trim()) ||
    !sleepOk ||
    !wakeOk ||
    !isValidTimeZone(timezone) ||
    apps.length + databases.length === 0

  const cards: PresetCard[] = SLEEP_PRESETS.map((p) => {
    const hours = savedHours(p.sleep, p.wake)
    return {
      id: p.id,
      label: t(`preset.${p.id}`),
      caption:
        p.id === 'custom' ? t('saves.custom') : t('saves.hours', { hours }),
      bar: p.id === 'custom' ? [] : dayBar(weekGrid(p.sleep, p.wake)),
    }
  })

  const upcoming = (() => {
    if (!showRuns || !isValidTimeZone(timezone)) return []
    const kinds = [
      ['sleep', parseCron(sleepCron)],
      ['wake', parseCron(wakeCron)],
    ] as const
    return kinds
      .flatMap(([kind, spec]) =>
        spec
          ? nextRuns(spec, timezone, now, RUNS).map((at) => ({ kind, at }))
          : [],
      )
      .sort((a, b) => a.at - b.at)
      .slice(0, RUNS)
  })()
  const fmt = new Intl.DateTimeFormat(i18n.language, {
    timeZone: isValidTimeZone(timezone) ? timezone : 'UTC',
    dateStyle: 'medium',
    timeStyle: 'short',
  })

  const pick = (id: string) => {
    const p = SLEEP_PRESETS.find((x) => x.id === id)
    if (!p) return
    if (id === 'custom') {
      setAdvanced(true)
      return
    }
    setSleepCron(p.sleep)
    setWakeCron(p.wake)
  }

  const submit = () => {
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

  return (
    <RecommendFirstShell
      label={t('form.label')}
      advancedOpen={advanced}
      onAdvancedChange={setAdvanced}
      advancedLabel={t(advanced ? 'adv.hide' : 'adv.show')}
      onSubmit={submit}
      recommended={
        <div className="space-y-3">
          <PresetCards
            cards={cards}
            value={preset}
            onChange={pick}
            ariaLabel={t('form.preset')}
          />
          <div className="flex flex-wrap items-start gap-4">
            <div className="min-w-0 flex-1 basis-72 space-y-1">
              <WeekHourGrid
                grid={grid}
                locale={i18n.language}
                label={t('preview.grid')}
              />
              <p className="text-xs text-muted-foreground">
                {t('saves.hours', { hours: savedHours(sleepCron, wakeCron) })}
              </p>
            </div>
            <div className="min-w-0 flex-1 basis-72 space-y-2">
              <TimezoneChip
                value={timezone}
                onChange={setTimezone}
                ariaLabel={t('form.timezone')}
                searchPlaceholder={t('tz.search')}
                emptyMessage={t('tz.none')}
              />
              <SleepTargetPicker
                apps={apps}
                databases={databases}
                onApps={setApps}
                onDatabases={setDatabases}
              />
            </div>
          </div>
          {showRuns ? (
            <ol
              aria-label={t('runs.label')}
              className="space-y-0.5 text-xs text-muted-foreground"
            >
              {upcoming.length === 0 ? <li>{t('runs.none')}</li> : null}
              {upcoming.map((r) => (
                <li key={`${r.kind}-${r.at}`}>
                  {t(`runs.${r.kind}`)} {fmt.format(new Date(r.at))}
                </li>
              ))}
            </ol>
          ) : null}
        </div>
      }
      advanced={
        <div className="flex flex-wrap items-start gap-3">
          <label className="flex flex-col gap-1 text-xs text-muted-foreground">
            {t('form.name')}
            <Input
              value={effectiveName}
              maxLength={64}
              className="h-8 w-44"
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </label>
          <CronField
            label={t('form.sleepCron')}
            value={sleepCron}
            onChange={setSleepCron}
          />
          <CronField
            label={t('form.wakeCron')}
            value={wakeCron}
            onChange={setWakeCron}
          />
        </div>
      }
      footer={
        <>
          <Button
            type="submit"
            size="sm"
            disabled={incomplete || create.isPending}
          >
            {t('form.create')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-pressed={showRuns}
            onClick={() => {
              setShowRuns(!showRuns)
            }}
          >
            {t('runs.button', { count: RUNS })}
          </Button>
          {create.error ? (
            <span role="alert" className="text-sm text-destructive">
              {create.error.message}
            </span>
          ) : null}
        </>
      }
    />
  )
}

// ref: fe8bd4896c75
