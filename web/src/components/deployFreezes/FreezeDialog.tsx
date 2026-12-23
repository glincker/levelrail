import { useId, useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { PresetCards } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  freezeProblem,
  fromLocalInput,
  parseApps,
  presetWindow,
  toLocalInput,
  type FreezePreset,
  type FreezeProblem,
} from '@/lib/deployFreeze'
import {
  useSaveDeployFreeze,
  type DeployFreeze,
  type DeployFreezeInput,
  type FreezeKind,
  type FreezeScope,
} from '../../queries/deployFreezes'

const PRESET_IDS = ['tomorrow', 'weekend', 'next24', 'custom'] as const
const ADVANCED_PROBLEMS = new Set<FreezeProblem>([
  'weekdays',
  'time',
  'duration',
  'environment',
  'apps',
])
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
const PROBLEM_KEYS = {
  name: 'errors.name',
  window: 'errors.window',
  weekdays: 'errors.weekdays',
  time: 'errors.time',
  duration: 'errors.duration',
  environment: 'errors.environment',
  apps: 'errors.apps',
} as const satisfies Record<FreezeProblem, string>

function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

export function FreezeDialog({
  open,
  onOpenChange,
  freeze,
}: Readonly<{
  open: boolean
  onOpenChange: (open: boolean) => void
  freeze: DeployFreeze | null
}>) {
  const formId = useId()
  const { t, i18n } = useTranslation('deployFreezes')
  const tx = useUntypedNamespaceT('deployFreezes')
  const save = useSaveDeployFreeze()
  const [name, setName] = useState(freeze?.name ?? tx('defaultName'))
  const [advancedOpen, setAdvancedOpen] = useState(freeze !== null)
  const [preset, setPreset] = useState<FreezePreset>(
    freeze ? 'custom' : 'tomorrow',
  )
  const [now] = useState(() => new Date())
  const [kind, setKind] = useState<FreezeKind>(freeze?.kind ?? 'once')
  const [startsAt, setStartsAt] = useState(toLocalInput(freeze?.starts_at))
  const [endsAt, setEndsAt] = useState(toLocalInput(freeze?.ends_at))
  const [weekdays, setWeekdays] = useState<number[]>(freeze?.weekdays ?? [5])
  const [startTime, setStartTime] = useState(freeze?.start_time ?? '17:00')
  const [duration, setDuration] = useState(
    String(freeze?.duration_minutes ?? 1440),
  )
  const [timezone, setTimezone] = useState(freeze?.timezone ?? browserZone())
  const [scope, setScope] = useState<FreezeScope>(freeze?.scope ?? 'all')
  const [environment, setEnvironment] = useState(freeze?.environment ?? '')
  const [apps, setApps] = useState((freeze?.apps ?? []).join(', '))
  const [reason, setReason] = useState(freeze?.reason ?? '')
  const [enabled, setEnabled] = useState(freeze?.enabled ?? true)

  const resolved = useMemo(
    () => (preset === 'custom' ? null : presetWindow(preset, now)),
    [preset, now],
  )
  const fmt = (d: Date) =>
    new Intl.DateTimeFormat(i18n.language, {
      weekday: 'short',
      day: 'numeric',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
    }).format(d)
  const startsIso = resolved
    ? resolved.start.toISOString()
    : fromLocalInput(startsAt)
  const endsIso = resolved ? resolved.end.toISOString() : fromLocalInput(endsAt)

  const body: DeployFreezeInput = {
    name: name.trim(),
    kind,
    starts_at: kind === 'once' ? startsIso : undefined,
    ends_at: kind === 'once' ? endsIso : undefined,
    weekdays: kind === 'weekly' ? weekdays : undefined,
    start_time: kind === 'weekly' ? startTime : undefined,
    duration_minutes: kind === 'weekly' ? Number(duration) : undefined,
    timezone,
    scope,
    environment: scope === 'environment' ? environment.trim() : undefined,
    apps: scope === 'apps' ? parseApps(apps) : undefined,
    reason: reason.trim() || undefined,
    enabled,
  }
  const problem = freezeProblem(body)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    save.mutate(
      { id: freeze?.id ?? null, body },
      { onSuccess: () => onOpenChange(false) },
    )
  }
  const choosePreset = (id: string) => {
    const next = id as FreezePreset
    if (next === 'custom' && resolved) {
      setStartsAt(toLocalInput(resolved.start.toISOString()))
      setEndsAt(toLocalInput(resolved.end.toISOString()))
    }
    setPreset(next)
  }
  const toggleDay = (d: number) =>
    setWeekdays((p) =>
      p.includes(d) ? p.filter((x) => x !== d) : [...p, d].sort(),
    )

  const field = 'grid gap-1 text-xs text-muted-foreground'
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      title={freeze ? t('editTitle') : t('createTitle')}
      focusBody
    >
      <div className="grid gap-4">
        <form id={formId} onSubmit={submit} className="grid gap-3">
          <RecommendFirstShell
            bare
            label={tx('formLabel')}
            advancedOpen={
              advancedOpen ||
              (problem !== null && ADVANCED_PROBLEMS.has(problem))
            }
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tx('advanced')}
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
                {kind === 'once' ? (
                  <div className="grid gap-1.5">
                    <PresetCards
                      ariaLabel={tx('window')}
                      value={preset}
                      onChange={choosePreset}
                      className="sm:grid-cols-2 lg:grid-cols-4"
                      cards={PRESET_IDS.map((id) => ({
                        id,
                        label: tx(`presets.${id}`),
                        caption:
                          id === 'custom'
                            ? tx('presetCustomHint')
                            : tx('presetEnds', {
                                end: fmt(presetWindow(id, now).end),
                              }),
                      }))}
                    />
                    {preset === 'custom' ? (
                      <div className="grid gap-3 sm:grid-cols-2">
                        <label className={field}>
                          {t('startsAt')}
                          <Input
                            type="datetime-local"
                            value={startsAt}
                            onChange={(e) => setStartsAt(e.target.value)}
                            aria-invalid={problem === 'window'}
                            className="h-8 text-sm"
                          />
                        </label>
                        <label className={field}>
                          {t('endsAt')}
                          <Input
                            type="datetime-local"
                            value={endsAt}
                            onChange={(e) => setEndsAt(e.target.value)}
                            aria-invalid={problem === 'window'}
                            className="h-8 text-sm"
                          />
                        </label>
                      </div>
                    ) : resolved ? (
                      <p className="text-xs text-muted-foreground">
                        {tx('resolved', {
                          start: fmt(resolved.start),
                          end: fmt(resolved.end),
                          zone: timezone,
                        })}
                      </p>
                    ) : null}
                  </div>
                ) : null}
                <label className={field}>
                  {t('reason')}
                  <Input
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder={tx('reasonPlaceholder')}
                    className="h-8 text-sm"
                  />
                </label>
              </div>
            }
            advanced={
              <div className="grid gap-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <label className={field}>
                    {t('kind')}
                    <NativeSelect
                      value={kind}
                      onChange={(e) => setKind(e.target.value as FreezeKind)}
                      className="h-8 text-sm"
                    >
                      <option value="once">{t('kinds.once')}</option>
                      <option value="weekly">{t('kinds.weekly')}</option>
                    </NativeSelect>
                  </label>
                  <label className={field}>
                    {t('timezone')}
                    <Input
                      value={timezone}
                      onChange={(e) => setTimezone(e.target.value)}
                      className="h-8 text-sm"
                    />
                  </label>
                  {kind === 'weekly' ? (
                    <>
                      <label className={field}>
                        {t('startTime')}
                        <Input
                          type="time"
                          value={startTime}
                          onChange={(e) => setStartTime(e.target.value)}
                          aria-invalid={problem === 'time'}
                          className="h-8 text-sm"
                        />
                      </label>
                      <label className={field}>
                        {t('duration')}
                        <Input
                          type="number"
                          min={1}
                          value={duration}
                          onChange={(e) => setDuration(e.target.value)}
                          aria-invalid={problem === 'duration'}
                          className="h-8 text-sm"
                        />
                      </label>
                    </>
                  ) : null}
                  <label className={field}>
                    {t('scope')}
                    <NativeSelect
                      value={scope}
                      onChange={(e) => setScope(e.target.value as FreezeScope)}
                      className="h-8 text-sm"
                    >
                      <option value="all">{t('scopes.all')}</option>
                      <option value="environment">
                        {t('scopes.environment')}
                      </option>
                      <option value="apps">{t('scopes.apps')}</option>
                    </NativeSelect>
                  </label>
                </div>
                {kind === 'weekly' ? (
                  <fieldset className="flex flex-wrap items-center gap-1.5">
                    <legend className="mb-1 text-xs text-muted-foreground">
                      {t('days')}
                    </legend>
                    {WEEKDAYS.map((d) => (
                      <Button
                        key={d}
                        type="button"
                        size="sm"
                        variant={weekdays.includes(d) ? 'default' : 'outline'}
                        aria-pressed={weekdays.includes(d)}
                        onClick={() => toggleDay(d)}
                      >
                        {t(WEEKDAY_KEYS[d])}
                      </Button>
                    ))}
                  </fieldset>
                ) : null}
                {scope === 'environment' ? (
                  <label className={field}>
                    {t('environment')}
                    <Input
                      value={environment}
                      onChange={(e) => setEnvironment(e.target.value)}
                      aria-invalid={problem === 'environment'}
                      className="h-8 text-sm"
                    />
                  </label>
                ) : null}
                {scope === 'apps' ? (
                  <label className={field}>
                    {t('apps')}
                    <Input
                      value={apps}
                      onChange={(e) => setApps(e.target.value)}
                      placeholder={t('appsHint')}
                      aria-invalid={problem === 'apps'}
                      className="h-8 text-sm"
                    />
                  </label>
                ) : null}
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
              {t(PROBLEM_KEYS[problem])}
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
            <Button
              type="submit"
              form={formId}
              disabled={problem !== null || save.isPending}
            >
              {save.isPending ? t('saving') : t('save')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}

// ref: 2b5db6984264
