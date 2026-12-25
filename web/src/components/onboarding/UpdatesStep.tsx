import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  DEFAULT_MINUTES,
  DURATION_CHOICES,
  buildWindowCron,
  formatClock,
  parseClock,
  parseWindowCron,
  type WindowDays,
} from '@/lib/autoUpdateWindow'
import { formatSize } from '../../lib/format'
import {
  updateSettingsQueryOptions,
  updatesQueryOptions,
  useSetUpdateSettings,
  type UpdateSettings,
} from '../../queries/updates'
import {
  policyInput,
  policyQueryOptions,
  useBackupNow,
  useRecheckPreflight,
  useSetPolicy,
  type UpgradePolicy,
} from '../../queries/upgradeSchedule'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { RelativeTime } from '../kit'
import { ChoiceGroup } from '../settings/ChoiceGroup'
import { AutoUpdateStatus } from '../settings/updates/AutoUpdateStatus'
import { formatDateTime } from '../../lib/formatDate'

const LEVELS = ['patch', 'any'] as const
type Level = (typeof LEVELS)[number]
const DAYS: readonly WindowDays[] = ['daily', 'weekdays', 'weekends']

/** What runs now, when the server last looked, and a way to look again. */
function VersionRow({
  lastCheck,
  readOnly = false,
}: {
  lastCheck?: string
  readOnly?: boolean
}) {
  const { t } = useTranslation('onboarding')
  const { data } = useQuery({ ...updatesQueryOptions(), retry: false })
  const check = useRecheckPreflight({ inlineError: true })
  const checked = data?.checked_at ?? lastCheck
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-foreground/4 px-4 py-3">
      <RefreshCwGlassIcon
        aria-hidden="true"
        className="size-7 shrink-0 text-brand"
      />
      <div role="status" className="min-w-0 flex-1 basis-48">
        <p className="text-base font-semibold tabular-nums">
          {data?.update_available && data.latest_version
            ? t('updates.available', { version: data.latest_version })
            : t('updates.current', { version: data?.current_version ?? '' })}
        </p>
        <p className="text-sm text-muted-foreground">
          {check.isError ? (
            <span className="text-tone-danger">{check.error.message}</span>
          ) : checked ? (
            <>
              {t('updates.lastCheck')}{' '}
              <RelativeTime key={checked} at={checked} />
            </>
          ) : (
            t('updates.neverChecked')
          )}
        </p>
      </div>
      {readOnly ? null : (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          {t(check.isPending ? 'updates.checking' : 'updates.checkNow')}
        </Button>
      )}
    </div>
  )
}

function BackupRow() {
  const { t } = useTranslation('onboarding')
  const backup = useBackupNow()
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-foreground/4 px-4 py-3">
      <ArchiveRestoreGlassIcon
        aria-hidden="true"
        className="size-7 shrink-0 text-brand"
      />
      <div role="status" className="min-w-0 flex-1 basis-48">
        <p className="text-base font-semibold">{t('updates.backupTitle')}</p>
        <p className="text-sm text-muted-foreground wrap-anywhere">
          {backup.isError ? (
            <span className="text-tone-danger">{backup.error.message}</span>
          ) : backup.data ? (
            t('updates.backupDone', {
              size: formatSize(backup.data.backup.size_bytes),
            })
          ) : (
            t('updates.backupHint')
          )}
        </p>
      </div>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={backup.isPending}
        onClick={() => backup.mutate()}
      >
        {t(backup.isPending ? 'updates.backingUp' : 'updates.backupNow')}
      </Button>
    </div>
  )
}

function Plan({
  policy,
  settings,
}: {
  policy: UpgradePolicy
  settings: UpdateSettings
}) {
  const { t } = useTranslation(['onboarding', 'updates'])
  const savePolicy = useSetPolicy()
  const saveSettings = useSetUpdateSettings()
  const id = useId()
  const parts = parseWindowCron(policy.window_cron)
  const storedLevel: Level = policy.mode === 'any' ? 'any' : 'patch'
  const storedStart = formatClock(parts.hour, parts.minute)
  const storedMinutes = policy.window_duration_minutes || DEFAULT_MINUTES
  const [level, setLevel] = useState<Level>(storedLevel)
  const [start, setStart] = useState(storedStart)
  const [minutes, setMinutes] = useState(storedMinutes)
  const [days, setDays] = useState<WindowDays>(parts.days)
  const clock = parseClock(start)
  // Both halves must be on: a window finds nothing while the server never looks for releases.
  const on =
    policy.mode !== 'off' && !policy.paused && settings.auto_update_enabled
  const changed =
    level !== storedLevel ||
    start !== storedStart ||
    minutes !== storedMinutes ||
    days !== parts.days
  const saving = savePolicy.isPending || saveSettings.isPending
  const error = savePolicy.error ?? saveSettings.error
  const zone = policy.timezone || policy.server_timezone
  const next = policy.next_window ? new Date(policy.next_window.start) : null
  const durations = [...new Set([...DURATION_CHOICES, minutes])].sort(
    (a, b) => a - b,
  )
  const dayOptions = parts.days === 'custom' ? [...DAYS, parts.days] : DAYS

  const save = async (turnOn: boolean) => {
    if (!clock) return
    savePolicy.reset()
    saveSettings.reset()
    try {
      await savePolicy.mutateAsync(
        policyInput(policy, {
          mode: turnOn ? level : 'off',
          paused: turnOn ? false : policy.paused,
          window_cron: buildWindowCron({ ...clock, days }, policy.window_cron),
          window_duration_minutes: minutes,
        }),
      )
      if (turnOn && !settings.auto_update_enabled)
        await saveSettings.mutateAsync({
          channel: settings.channel,
          auto_update_enabled: true,
        })
    } catch {
      // Each mutation keeps its error, shown below.
    }
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        void save(true)
      }}
    >
      <ChoiceGroup<Level>
        label={t('updates:quick.level.label')}
        value={level}
        onChange={setLevel}
        defaultLabel=""
        recommendedLabel={t('wizard.suggested')}
        className="grid-cols-1 sm:grid-cols-2"
        options={LEVELS.map((value) => ({
          value,
          label: t(`updates:quick.level.${value}`),
          hint: t(`updates.levelHint.${value}`),
          isRecommended: value === 'patch',
        }))}
      />
      <div className="grid gap-3 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor={`${id}-start`}>
            {t('updates.startIn', { zone })}
          </FieldLabel>
          <Input
            id={`${id}-start`}
            type="time"
            value={start}
            aria-invalid={clock === null}
            onChange={(e) => setStart(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-length`}>
            {t('updates:quick.length')}
          </FieldLabel>
          <Select
            value={String(minutes)}
            onValueChange={(v) => {
              const hit = durations.find((d) => String(d) === v)
              if (hit) setMinutes(hit)
            }}
          >
            <SelectTrigger id={`${id}-length`} className="w-full">
              <SelectValue>
                {t('updates:quick.hours', { hours: minutes / 60 })}
              </SelectValue>
            </SelectTrigger>
            <SelectContent>
              {durations.map((d) => (
                <SelectItem key={d} value={String(d)}>
                  {t('updates:quick.hours', { hours: d / 60 })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-days`}>
            {t('updates:quick.daysLabel')}
          </FieldLabel>
          <Select
            value={days}
            onValueChange={(v) => {
              const hit = dayOptions.find((d) => d === v)
              if (hit) setDays(hit)
            }}
          >
            <SelectTrigger id={`${id}-days`} className="w-full">
              <SelectValue>{t(`updates:quick.dayOption.${days}`)}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {dayOptions.map((d) => (
                <SelectItem key={d} value={d}>
                  {t(`updates:quick.dayOption.${d}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      <div className="flex min-h-9 flex-wrap items-center gap-3">
        {!on || changed ? (
          <Button type="submit" disabled={saving || clock === null}>
            {t(on ? 'updates.save' : 'updates.turnOn')}
          </Button>
        ) : null}
        {on ? (
          <>
            <p role="status" className="flex items-center gap-2 text-sm">
              <CircleCheckGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-tone-success"
              />
              {next && !Number.isNaN(next.getTime())
                ? t('updates.next', {
                    when: formatDateTime(next, {
                      weekday: 'long',
                      hour: '2-digit',
                      minute: '2-digit',
                    }),
                  })
                : t('updates.on')}
            </p>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-muted-foreground"
              disabled={saving}
              onClick={() => void save(false)}
            >
              {t('updates.turnOff')}
            </Button>
          </>
        ) : null}
      </div>
    </form>
  )
}

/** UpdatesStep picks what installs itself and when, and turns both halves of it on with one button. */
export default function UpdatesStep() {
  const { t } = useTranslation('onboarding')
  const policy = useQuery(policyQueryOptions())
  const settings = useQuery({ ...updateSettingsQueryOptions(), retry: false })
  const error = policy.error ?? settings.error
  if (error)
    return (
      <div className="space-y-3">
        <ApiErrorAlert error={error} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void policy.refetch()
            void settings.refetch()
          }}
        >
          {t('errors.retry')}
        </Button>
      </div>
    )
  // The policy reads as null for anyone who may not change it.
  if (policy.data === null) return <VersionRow readOnly />
  if (!policy.data || !settings.data)
    return <Skeleton aria-hidden="true" className="h-64 w-full rounded-2xl" />
  const status = policy.data.status
  return (
    <div className="space-y-4">
      <VersionRow lastCheck={status?.last_check_at} />
      {status?.state === 'blocked' ? (
        <AutoUpdateStatus status={status} />
      ) : (
        <Plan policy={policy.data} settings={settings.data} />
      )}
      <BackupRow />
    </div>
  )
}

// ref: b28135f68790
