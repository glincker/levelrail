import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  useSaveOnCallSchedule,
  type OnCallHandoff,
  type OnCallSchedule,
  type OnCallScheduleInput,
} from '../../queries/oncall'
import type { UserResource } from '../../queries/users'
import { validateSchedule } from '@/lib/oncallValidate'
import { ONCALL_PRESETS, matchOnCallPreset } from '@/lib/oncallPresets'
import { PresetCards } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { TruncatedText } from '@/components/ui/TruncatedText'

const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6] as const
const WEEKDAY_KEYS = [
  'weekdays.0',
  'weekdays.1',
  'weekdays.2',
  'weekdays.3',
  'weekdays.4',
  'weekdays.5',
  'weekdays.6',
] as const

function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

export function ScheduleDialog({
  open,
  onOpenChange,
  schedule,
  users,
  nameOf,
}: Readonly<{
  open: boolean
  onOpenChange: (open: boolean) => void
  schedule: OnCallSchedule | null
  users: UserResource[]
  nameOf: (id: string) => string
}>) {
  const t = useUntypedNamespaceT('oncall')
  const tx = useUntypedNamespaceT('connectSetup')
  const save = useSaveOnCallSchedule()
  const [name, setName] = useState(
    schedule?.name ?? tx('oncallDialog.defaultName'),
  )
  const [timezone, setTimezone] = useState(schedule?.timezone ?? browserZone())
  const [handoff, setHandoff] = useState<OnCallHandoff>(
    schedule?.handoff ?? 'weekly',
  )
  const [weekday, setWeekday] = useState(schedule?.handoff_weekday ?? 1)
  const [time, setTime] = useState(schedule?.handoff_time ?? '09:00')
  const [start, setStart] = useState(
    schedule?.start_date ?? new Date().toISOString().slice(0, 10),
  )
  const [enabled, setEnabled] = useState(schedule?.enabled ?? true)
  const [members, setMembers] = useState<string[]>(
    schedule?.members.map((m) => m.user_id) ?? [],
  )
  const [pick, setPick] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(schedule !== null)
  const problem = validateSchedule({
    name,
    timezone,
    handoff_time: time,
    start_date: start,
  })
  const preset = matchOnCallPreset(handoff, weekday, time)
  const choosePreset = (id: string) => {
    const p = ONCALL_PRESETS.find((x) => x.id === id)
    if (!p) return
    setHandoff(p.handoff)
    setWeekday(p.weekday)
    setTime(p.time)
  }
  const pickable = users.filter((u) => !members.includes(u.id))

  const move = (i: number, by: number) =>
    setMembers((prev) => {
      const next = [...prev]
      const j = i + by
      if (j < 0 || j >= next.length) return prev
      ;[next[i], next[j]] = [next[j] as string, next[i] as string]
      return next
    })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    const keep = new Map(schedule?.members.map((m) => [m.user_id, m]) ?? [])
    const body: OnCallScheduleInput = {
      name: name.trim(),
      timezone,
      handoff,
      handoff_weekday: weekday,
      handoff_time: time,
      start_date: start,
      app: schedule?.app,
      default_channel_id: schedule?.default_channel_id,
      members: members.map((id) => keep.get(id) ?? { user_id: id }),
      steps: schedule?.steps ?? [],
      enabled,
    }
    save.mutate(
      { id: schedule?.id ?? null, body },
      { onSuccess: () => onOpenChange(false) },
    )
  }

  const field = 'grid gap-1 text-xs text-muted-foreground'
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {schedule ? t('editTitle') : t('createTitle')}
          </DialogTitle>
        </ModalHeader>
        <form onSubmit={submit} className="grid gap-3">
          <RecommendFirstShell
            bare
            label={tx('oncallDialog.formLabel')}
            advancedOpen={
              advancedOpen || (problem !== null && problem !== 'name')
            }
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tx('oncallDialog.advanced')}
            onSubmit={() => undefined}
            recommended={
              <div className="grid gap-3">
                <label className={field}>
                  {t('name')}
                  <Input
                    autoFocus
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    aria-invalid={problem === 'name'}
                    className="h-8 text-sm"
                  />
                </label>

                <PresetCards
                  ariaLabel={tx('oncallDialog.rotationPreset')}
                  value={preset ?? ''}
                  onChange={choosePreset}
                  className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                  cards={ONCALL_PRESETS.map((p) => ({
                    id: p.id,
                    label: tx(`oncallDialog.presets.${p.id}`),
                    caption:
                      p.handoff === 'daily'
                        ? tx('oncallDialog.presetDaily', { time: p.time })
                        : tx('oncallDialog.presetWeekly', {
                            day: t(
                              WEEKDAY_KEYS[
                                p.weekday
                              ] as (typeof WEEKDAY_KEYS)[number],
                            ),
                            time: p.time,
                          }),
                  }))}
                />
              </div>
            }
            advanced={
              <div className="grid gap-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <label className={field}>
                    {t('timezone')}
                    <Input
                      value={timezone}
                      onChange={(e) => setTimezone(e.target.value)}
                      aria-invalid={problem === 'timezone'}
                      className="h-8 text-sm"
                    />
                  </label>
                  <label className={field}>
                    {t('handoff')}
                    <NativeSelect
                      value={handoff}
                      onChange={(e) =>
                        setHandoff(e.target.value as OnCallHandoff)
                      }
                      className="h-8 text-sm"
                    >
                      <option value="daily">{t('daily')}</option>
                      <option value="weekly">{t('weekly')}</option>
                    </NativeSelect>
                  </label>
                  {handoff === 'weekly' ? (
                    <label className={field}>
                      {t('weekday')}
                      <NativeSelect
                        value={weekday}
                        onChange={(e) => setWeekday(Number(e.target.value))}
                        className="h-8 text-sm"
                      >
                        {WEEKDAYS.map((d) => (
                          <option key={d} value={d}>
                            {t(WEEKDAY_KEYS[d])}
                          </option>
                        ))}
                      </NativeSelect>
                    </label>
                  ) : null}
                  <label className={field}>
                    {t('handoffTime')}
                    <Input
                      type="time"
                      value={time}
                      onChange={(e) => setTime(e.target.value)}
                      aria-invalid={problem === 'time'}
                      className="h-8 text-sm"
                    />
                  </label>
                  <label className={field}>
                    {t('startDate')}
                    <Input
                      type="date"
                      value={start}
                      onChange={(e) => setStart(e.target.value)}
                      aria-invalid={problem === 'date'}
                      className="h-8 text-sm"
                    />
                  </label>
                </div>
                <fieldset className="grid gap-1.5">
                  <legend className="text-xs text-muted-foreground">
                    {t('rotation')}
                  </legend>
                  <ol className="grid gap-1">
                    {members.map((id, i) => (
                      <li key={id} className="flex items-center gap-2 text-sm">
                        <span className="w-5 tabular-nums text-muted-foreground">
                          {i + 1}
                        </span>
                        <TruncatedText
                          as="span"
                          text={nameOf(id)}
                          className="min-w-0 flex-1 truncate"
                        />
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={i === 0}
                          aria-label={t('moveUp', { name: nameOf(id) })}
                          onClick={() => move(i, -1)}
                        >
                          {t('up')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={i === members.length - 1}
                          aria-label={t('moveDown', { name: nameOf(id) })}
                          onClick={() => move(i, 1)}
                        >
                          {t('down')}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          aria-label={t('removeMember', { name: nameOf(id) })}
                          onClick={() =>
                            setMembers((p) => p.filter((m) => m !== id))
                          }
                        >
                          {t('remove')}
                        </Button>
                      </li>
                    ))}
                  </ol>
                  <div className="flex items-center gap-2">
                    {users.length > 0 ? (
                      <NativeSelect
                        aria-label={t('addMember')}
                        value={pick}
                        onChange={(e) => setPick(e.target.value)}
                        className="h-8 flex-1 text-sm"
                      >
                        <option value="">{t('pickPerson')}</option>
                        {pickable.map((u) => (
                          <option key={u.id} value={u.id}>
                            {u.display_name || u.email}
                          </option>
                        ))}
                      </NativeSelect>
                    ) : (
                      <Input
                        aria-label={t('addMember')}
                        placeholder={t('userIdPlaceholder')}
                        value={pick}
                        onChange={(e) => setPick(e.target.value)}
                        className="h-8 flex-1 text-sm"
                      />
                    )}
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!pick.trim() || members.includes(pick.trim())}
                      onClick={() => {
                        setMembers((p) => [...p, pick.trim()])
                        setPick('')
                      }}
                    >
                      {t('addMember')}
                    </Button>
                  </div>
                </fieldset>
                <label className="flex items-center gap-2 text-sm">
                  <Switch
                    checked={enabled}
                    onCheckedChange={setEnabled}
                    size="sm"
                  />
                  {t('enabled')}
                </label>
              </div>
            }
          />
          {problem ? (
            <p role="alert" className="text-xs text-destructive">
              {t(`errors.${problem}`)}
            </p>
          ) : null}
          {save.isError ? (
            <p role="alert" className="text-xs text-destructive">
              {save.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={problem !== null || save.isPending}>
              {save.isPending ? t('saving') : t('save')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}

// ref: 577b8e6c05ba
