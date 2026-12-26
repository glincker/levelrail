import { useEffect, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, ClockGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { SearchSelect } from '@/components/ui/search-select'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { buildWindowCron } from '@/lib/autoUpdateWindow'
import {
  buildZoneOptions,
  zoneClock,
  zoneDisplayName,
} from '@/lib/timezoneOptions'
import { browserTimezone, supportedTimezones } from '@/lib/userPreferences'
import {
  isUntouchedZone,
  localClock,
  startingClock,
  utcClock,
} from '@/lib/zoneTime'
import {
  policyInput,
  useSetPolicy,
  type UpgradePolicy,
} from '@/queries/upgradeSchedule'

const HOURS = Array.from({ length: 24 }, (_, h) => h)
const TICK_MS = 30_000

/** ServerZonePlan picks the zone and hour of this server's update window and saves only those. */
export function ServerZonePlan({ policy }: { policy: UpgradePolicy }) {
  const { t } = useTranslation('onboarding')
  const save = useSetPolicy()
  const id = useId()
  const detected = browserTimezone()
  const untouched = isUntouchedZone(policy)
  const start = startingClock(policy)
  const [zone, setZone] = useState(
    untouched ? detected : policy.timezone || policy.server_timezone,
  )
  const [hour, setHour] = useState(start.hour)
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const timer = setInterval(() => setNow(new Date()), TICK_MS)
    return () => clearInterval(timer)
  }, [])
  const options = useMemo(() => {
    const all = supportedTimezones()
    const extra = [detected, zone].filter((z) => z && !all.includes(z))
    return buildZoneOptions([...new Set([...extra, ...all])], now)
  }, [detected, zone, now])
  const cron = buildWindowCron(
    { hour, minute: start.minute, days: start.days },
    policy.window_cron,
  )
  const changed =
    !policy.updated_at ||
    zone !== policy.timezone ||
    cron !== policy.window_cron

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(policyInput(policy, { timezone: zone, window_cron: cron }))
      }}
    >
      <div className="grid gap-3 sm:grid-cols-[2fr_1fr]">
        <Field>
          <FieldLabel htmlFor={`${id}-zone`}>{t('zone.label')}</FieldLabel>
          <SearchSelect
            id={`${id}-zone`}
            options={options}
            value={zone}
            onValueChange={setZone}
            groupLabels={{ common: t('zone.common'), all: t('zone.all') }}
            searchPlaceholder={t('zone.search')}
            emptyMessage={t('zone.empty')}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-hour`}>{t('zone.hour')}</FieldLabel>
          <Select
            value={String(hour)}
            disabled={start.days === 'custom'}
            onValueChange={(v) => {
              const hit = HOURS.find((h) => String(h) === v)
              if (hit !== undefined) setHour(hit)
            }}
          >
            <SelectTrigger
              id={`${id}-hour`}
              className="w-full data-[size=default]:h-9"
            >
              <SelectValue>{localClock(hour, start.minute)}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {HOURS.map((h) => (
                <SelectItem key={h} value={String(h)}>
                  {localClock(h, start.minute)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      <div className="flex items-start gap-3 rounded-2xl bg-foreground/4 px-4 py-3">
        <ClockGlassIcon
          aria-hidden="true"
          className="size-7 shrink-0 text-brand"
        />
        <div className="min-w-0 flex-1">
          <p className="text-base font-semibold tabular-nums">
            {t('zone.now', {
              time: zoneClock(zone, now),
              zone: zoneDisplayName(zone),
            })}
          </p>
          <p role="status" className="text-sm text-muted-foreground">
            {start.days === 'custom'
              ? t('zone.custom')
              : t('zone.preview', {
                  time: localClock(hour, start.minute),
                  zone: zoneDisplayName(zone),
                  utc: utcClock(zone, hour, start.minute, now),
                })}
          </p>
          {policy.mode === 'off' ? (
            <p className="text-sm text-muted-foreground">{t('zone.off')}</p>
          ) : null}
        </div>
      </div>
      <p className="text-sm text-muted-foreground">{t('zone.scope')}</p>
      {save.error ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <div className="flex min-h-9 flex-wrap items-center gap-3">
        {changed ? (
          <Button type="submit" disabled={save.isPending}>
            {t('zone.save')}
          </Button>
        ) : (
          <p role="status" className="flex items-center gap-2 text-sm">
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="size-5 shrink-0 text-tone-success"
            />
            {t('zone.saved')}
          </p>
        )}
      </div>
    </form>
  )
}

// ref: f1c01f7c6de9
