import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon, PencilGlassIcon } from '@thesvg/ui-react'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Badge } from '@/components/ui/badge'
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
import { Switch } from '@/components/ui/switch'
import { toast, toastAction } from '@/components/ui/toast'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  buildWindowCron,
  DEFAULT_MINUTES,
  DURATION_CHOICES,
  formatClock,
  isValidTimezone,
  parseClock,
  parseWindowCron,
  windowEnd,
  type WindowDays,
} from '@/lib/autoUpdateWindow'
import { formatDate } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { selfUpgradeStatusQueryOptions } from '@/queries/selfUpgrade'
import {
  updateSettingsQueryOptions,
  updatesQueryOptions,
  useSetUpdateSettings,
  type UpdateChannel,
  type UpdateSettings,
  type UpdateStatus,
} from '@/queries/updates'
import {
  policyInput,
  policyQueryOptions,
  useSetPolicy,
  type PolicyMode,
  type UpgradePolicy,
} from '@/queries/upgradeSchedule'
import { AutoUpdateStatus, FactRow } from './AutoUpdateStatus'
import { ChecklistChip } from './ChecklistChip'

const LEVELS = ['patch', 'any'] as const
// Days a release must age before it installs on its own.
const AGE_CHOICES = [0, 1, 2, 3, 7]
const DAY_CHOICES: WindowDays[] = ['daily', 'weekdays', 'weekends']

function ScheduleForm({
  policy,
  settings,
  onSaved,
}: {
  policy: UpgradePolicy
  settings: UpdateSettings
  onSaved: () => void
}) {
  const { t } = useTranslation('updates')
  const savePolicy = useSetPolicy()
  const saveSettings = useSetUpdateSettings()
  const parts = parseWindowCron(policy.window_cron)
  const [level, setLevel] = useState<PolicyMode>(
    policy.mode === 'any' ? 'any' : 'patch',
  )
  const [start, setStart] = useState(formatClock(parts.hour, parts.minute))
  const [minutes, setMinutes] = useState(
    policy.window_duration_minutes || DEFAULT_MINUTES,
  )
  const [days, setDays] = useState<WindowDays>(parts.days)
  const [age, setAge] = useState(policy.min_release_age_days)
  const [zone, setZone] = useState(policy.timezone || policy.server_timezone)
  const [channel, setChannel] = useState<UpdateChannel>(settings.channel)
  const channels = settings.offered_channels?.length
    ? settings.offered_channels
    : [settings.channel]
  const radioName = useId()
  const clock = parseClock(start)
  const zoneOk = isValidTimezone(zone)
  const valid = clock !== null && zoneOk
  const durations = DURATION_CHOICES.includes(minutes)
    ? DURATION_CHOICES
    : [...DURATION_CHOICES, minutes].sort((a, b) => a - b)

  const ages = AGE_CHOICES.includes(age)
    ? AGE_CHOICES
    : [...AGE_CHOICES, age].sort((a, b) => a - b)

  async function save(e: React.FormEvent) {
    e.preventDefault()
    if (!clock) return
    try {
      await savePolicy.mutateAsync(
        policyInput(policy, {
          mode: level,
          window_cron: buildWindowCron({ ...clock, days }, policy.window_cron),
          window_duration_minutes: minutes,
          timezone: zone.trim(),
          min_release_age_days: age,
        }),
      )
      if (channel !== settings.channel) {
        await saveSettings.mutateAsync({
          channel,
          auto_update_enabled: settings.auto_update_enabled,
        })
      }
    } catch (err) {
      toast.add({
        title: t('quick.error', { message: errorMessage(err) }),
        type: 'error',
      })
      return
    }
    toast.add({ title: t('quick.scheduleSaved'), type: 'success' })
    onSaved()
  }

  return (
    <form
      className="space-y-3 rounded-lg bg-muted/40 p-3"
      onSubmit={(e) => void save(e)}
    >
      <fieldset className="space-y-1.5">
        <legend className="text-sm font-medium">
          {t('quick.level.label')}
        </legend>
        <div className="inline-flex rounded-lg border border-border p-0.5">
          {LEVELS.map((l) => (
            <label key={l} className="relative">
              <input
                type="radio"
                name={radioName}
                value={l}
                checked={level === l}
                onChange={() => setLevel(l)}
                className="peer sr-only"
              />
              <span className="block cursor-pointer rounded-md px-3 py-1 text-sm text-muted-foreground peer-checked:bg-primary peer-checked:text-primary-foreground peer-focus-visible:ring-2 peer-focus-visible:ring-ring">
                {t(`quick.level.${l}`)}
              </span>
            </label>
          ))}
        </div>
      </fieldset>
      <div className="grid grid-cols-2 gap-3">
        <Field>
          <FieldLabel htmlFor="au-start">{t('quick.start')}</FieldLabel>
          <Input
            id="au-start"
            type="time"
            value={start}
            aria-invalid={clock === null}
            onChange={(e) => setStart(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="au-length">{t('quick.length')}</FieldLabel>
          <Select
            value={String(minutes)}
            onValueChange={(v) => {
              const n = Number(v)
              if (!Number.isNaN(n)) setMinutes(n)
            }}
          >
            <SelectTrigger id="au-length" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {durations.map((d) => (
                <SelectItem key={d} value={String(d)}>
                  {t('quick.hours', { hours: d / 60 })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="au-days">{t('quick.daysLabel')}</FieldLabel>
          <Select
            value={days}
            onValueChange={(v) => {
              const hit = [...DAY_CHOICES, 'custom' as const].find(
                (d) => d === v,
              )
              if (hit) setDays(hit)
            }}
          >
            <SelectTrigger id="au-days" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {DAY_CHOICES.map((d) => (
                <SelectItem key={d} value={d}>
                  {t(`quick.dayOption.${d}`)}
                </SelectItem>
              ))}
              {parts.days === 'custom' ? (
                <SelectItem value="custom">
                  {t('quick.dayOption.custom')}
                </SelectItem>
              ) : null}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="au-age">{t('quick.age')}</FieldLabel>
          <Select
            value={String(age)}
            onValueChange={(v) => {
              const n = Number(v)
              if (!Number.isNaN(n)) setAge(n)
            }}
          >
            <SelectTrigger id="au-age" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ages.map((d) => (
                <SelectItem key={d} value={String(d)}>
                  {t('quick.ageDays', { count: d })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field className={channels.length > 1 ? undefined : 'col-span-2'}>
          <FieldLabel htmlFor="au-zone">{t('quick.zone')}</FieldLabel>
          <Input
            id="au-zone"
            value={zone}
            aria-invalid={!zoneOk}
            aria-describedby="au-zone-help"
            onChange={(e) => setZone(e.target.value)}
          />
        </Field>
        {channels.length > 1 ? (
          <Field>
            <FieldLabel htmlFor="au-channel">{t('quick.channel')}</FieldLabel>
            <Select
              value={channel}
              onValueChange={(v) => {
                const hit = channels.find((c) => c === v)
                if (hit) setChannel(hit)
              }}
            >
              <SelectTrigger id="au-channel" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {channels.map((c) => (
                  <SelectItem key={c} value={c}>
                    {t(`channels.${c}.label`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        ) : null}
      </div>
      <p
        id="au-zone-help"
        role={zoneOk ? undefined : 'alert'}
        className={cn(
          'text-xs',
          zoneOk ? 'text-muted-foreground' : 'text-destructive',
        )}
      >
        {zoneOk
          ? t('quick.zoneHelp', { zone: policy.server_timezone })
          : t('quick.zoneInvalid')}
      </p>
      <Button
        type="submit"
        size="sm"
        disabled={!valid || savePolicy.isPending || saveSettings.isPending}
      >
        {t('quick.save')}
      </Button>
    </form>
  )
}

function errorMessage(err: unknown) {
  return err instanceof Error ? err.message : String(err)
}

function summaryParts(policy: UpgradePolicy) {
  const p = parseWindowCron(policy.window_cron)
  const minutes = policy.window_duration_minutes || DEFAULT_MINUTES
  return {
    days: p.days,
    start: formatClock(p.hour, p.minute),
    end: windowEnd(p.hour, p.minute, minutes),
  }
}

function Body({ children }: { children: ReactNode }) {
  return <div className="space-y-3 px-4 py-3">{children}</div>
}

/** StateLine says why nothing will install; it stays empty while all is well. */
function StateLine({
  policy,
  on,
  updateAvailable,
}: {
  policy: UpgradePolicy
  on: boolean
  updateAvailable: boolean
}) {
  const { t } = useTranslation('updates')
  const install = useQuery(selfUpgradeStatusQueryOptions()).data?.install
  const status = policy.status
  const state = status?.state
  if (policy.paused_until || (on && state === 'paused')) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {policy.paused_until
          ? t('quick.paused', {
              date: formatDate(new Date(policy.paused_until)),
            })
          : t('autoStatus.summary.paused')}
      </p>
    )
  }
  if (!on) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('quick.off')}
      </p>
    )
  }
  // The hero owns the reason for a host blocker, so this only points at its checklist.
  if (state === 'blocked' && install?.blocker) {
    return <ChecklistChip updateAvailable={updateAvailable} />
  }
  if (state !== 'blocked' && state !== 'degraded') return null
  const reason = status?.reason || status?.last_check_error || ''
  return (
    <div role="status" className="space-y-1 text-sm">
      <Badge variant={state === 'blocked' ? 'destructive' : 'warning'}>
        {t(`autoStatus.state.${state}`)}
      </Badge>
      <p className="break-words">
        {state === 'degraded'
          ? t('autoStatus.summary.degraded', { reason })
          : reason}
      </p>
    </div>
  )
}

function AutoUpdatesBody({
  policy,
  settings,
  update,
}: {
  policy: UpgradePolicy
  settings: UpdateSettings
  update: UpdateStatus | undefined
}) {
  const { t } = useTranslation('updates')
  const savePolicy = useSetPolicy()
  const saveSettings = useSetUpdateSettings()
  const [optimistic, setOptimistic] = useState<boolean | null>(null)
  const [editing, setEditing] = useState(false)
  const formId = useId()
  const on = optimistic ?? policy.mode !== 'off'
  const win = summaryParts(policy)

  async function apply(next: boolean, withUndo: boolean) {
    setOptimistic(next)
    const mode: PolicyMode = next
      ? policy.mode === 'any'
        ? 'any'
        : 'patch'
      : 'off'
    try {
      await savePolicy.mutateAsync(policyInput(policy, { mode }))
      // Background checks must be on for a window to ever find a release.
      if (next && !settings.auto_update_enabled) {
        await saveSettings.mutateAsync({
          channel: settings.channel,
          auto_update_enabled: true,
        })
      }
    } catch (err) {
      toast.add({
        title: t('quick.error', { message: errorMessage(err) }),
        type: 'error',
      })
      return
    } finally {
      setOptimistic(null)
    }
    toast.add({
      title: t(next ? 'quick.savedOn' : 'quick.savedOff'),
      type: 'success',
      ...(withUndo
        ? {
            actionProps: toastAction(
              t('quick.undo'),
              () => void apply(!next, false),
            ),
          }
        : {}),
    })
  }

  return (
    <Body>
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1 space-y-2">
          <StateLine
            policy={policy}
            on={on}
            updateAvailable={update?.update_available === true}
          />
          {on ? (
            <div className="flex min-h-6 items-center gap-2">
              <ClockGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-brand"
              />
              <TruncatedText
                text={t('quick.scheduleSummary', {
                  start: win.start,
                  end: win.end,
                  days: t(`quick.days.${win.days}`),
                  zone: policy.timezone || 'UTC',
                })}
                className="min-w-0 truncate text-sm font-medium"
              />
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-expanded={editing}
                aria-controls={formId}
                aria-label={t('quick.scheduleToggle')}
                title={t('quick.scheduleToggle')}
                onClick={() => setEditing((v) => !v)}
              >
                <PencilGlassIcon aria-hidden="true" className="size-4" />
              </Button>
            </div>
          ) : null}
        </div>
        <Switch
          checked={on}
          disabled={savePolicy.isPending || saveSettings.isPending}
          aria-label={t('quick.title')}
          onCheckedChange={(v) => void apply(v, true)}
        />
      </div>
      <div id={formId} hidden={!on || !editing}>
        {on && editing ? (
          <ScheduleForm
            key={`${policy.updated_at ?? ''}${policy.mode}`}
            policy={policy}
            settings={settings}
            onSaved={() => setEditing(false)}
          />
        ) : null}
      </div>
      <AutoUpdateStatus status={policy.status} checkedAt={update?.checked_at}>
        {on ? (
          <>
            <FactRow label={t('quick.level.label')}>
              {t(`quick.level.${policy.mode === 'any' ? 'any' : 'patch'}`)}
            </FactRow>
            <FactRow label={t('quick.age')}>
              {t('quick.ageDays', { count: policy.min_release_age_days })}
            </FactRow>
          </>
        ) : null}
      </AutoUpdateStatus>
      {!settings.auto_update_enabled ? (
        <p className="text-xs text-muted-foreground">
          {t(on ? 'quick.checkOffActive' : 'quick.checkOff')}
        </p>
      ) : null}
    </Body>
  )
}

/** AutoUpdatesCard is the master switch, its schedule line and the last results. */
export function AutoUpdatesCard() {
  const { t } = useTranslation('updates')
  const policy = useQuery(policyQueryOptions())
  const settings = useQuery(updateSettingsQueryOptions())
  const update = useQuery(updatesQueryOptions())
  if (policy.isError) {
    return (
      <Body>
        <ApiErrorAlert error={policy.error} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void policy.refetch()}
        >
          {t('page.retry')}
        </Button>
      </Body>
    )
  }
  if (!policy.data || !settings.data) {
    return (
      <Body>
        <Skeleton className="h-24 w-full" aria-hidden="true" />
      </Body>
    )
  }
  return (
    <AutoUpdatesBody
      policy={policy.data}
      settings={settings.data}
      update={update.data}
    />
  )
}
