import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { PresetCards } from '../schedule/PresetCards'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  maintenancePlan,
  type MaintenancePreset,
} from '../../lib/maintenancePresets'
import {
  useCreateScheduledMaintenance,
  type MaintenanceScope,
} from '../../queries/scheduledMaintenance'
import {
  browserTimeZone,
  fromLocalInputValue,
  toLocalInputValue,
} from '../../lib/zonedTime'

const SCOPES: MaintenanceScope[] = ['all', 'project', 'app']
const PRESET_IDS: MaintenancePreset[] = ['tonight', 'weekend', 'custom']

function planInputs(preset: 'tonight' | 'weekend', zone: string) {
  const plan = maintenancePlan(preset, Date.now(), zone)
  return {
    start: toLocalInputValue(plan.startMs, zone),
    end: toLocalInputValue(plan.endMs, zone),
    freeze: plan.freeze,
    lead: String(plan.leadMinutes),
  }
}

export function ScheduleMaintenanceDialog() {
  const { i18n } = useTranslation()
  const t = useUntypedNamespaceT('maintenance')
  const tx = useUntypedNamespaceT('connectSetup')
  const zone = browserTimeZone()
  const create = useCreateScheduledMaintenance()
  const [open, setOpen] = useState(false)
  const [preset, setPreset] = useState<MaintenancePreset>('tonight')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [title, setTitle] = useState(() => tx('maintenanceDialog.defaultTitle'))
  const [message, setMessage] = useState('')
  const [scope, setScope] = useState<MaintenanceScope>('all')
  const [target, setTarget] = useState('')
  const [start, setStart] = useState(() => planInputs('tonight', zone).start)
  const [end, setEnd] = useState(() => planInputs('tonight', zone).end)
  const [freeze, setFreeze] = useState(false)
  const [lead, setLead] = useState('60')
  const [formError, setFormError] = useState<string | null>(null)

  // Captions are computed on open so a stale tab never offers a past window.
  const [openedAt, setOpenedAt] = useState(0)
  const plans = useMemo(
    () =>
      open
        ? {
            tonight: maintenancePlan('tonight', openedAt, zone),
            weekend: maintenancePlan('weekend', openedAt, zone),
          }
        : null,
    [open, openedAt, zone],
  )
  const fmtStart = (ms: number) =>
    new Intl.DateTimeFormat(i18n.language, {
      timeZone: zone,
      weekday: 'short',
      hour: '2-digit',
      minute: '2-digit',
    }).format(ms)
  const fmtEnd = (ms: number) =>
    new Intl.DateTimeFormat(i18n.language, {
      timeZone: zone,
      hour: '2-digit',
      minute: '2-digit',
    }).format(ms)

  function applyPreset(next: 'tonight' | 'weekend') {
    const v = planInputs(next, zone)
    setStart(v.start)
    setEnd(v.end)
    setFreeze(v.freeze)
    setLead(v.lead)
  }

  function choosePreset(id: string) {
    const next = id as MaintenancePreset
    if (next === 'custom') {
      setAdvancedOpen(true)
    } else {
      applyPreset(next)
    }
    setPreset(next)
  }

  const custom = () => {
    setPreset('custom')
  }

  function reset() {
    setPreset('tonight')
    setAdvancedOpen(false)
    setTitle(tx('maintenanceDialog.defaultTitle'))
    setMessage('')
    setScope('all')
    setTarget('')
    applyPreset('tonight')
    setFormError(null)
    create.reset()
  }

  function submit(e: React.FormEvent) {
    e.preventDefault()
    const startsAt = fromLocalInputValue(start, zone)
    const endsAt = fromLocalInputValue(end, zone)
    if (Number.isNaN(startsAt) || Number.isNaN(endsAt) || endsAt <= startsAt) {
      setFormError(t('form.badRange'))
      return
    }
    setFormError(null)
    const leadMinutes = Math.max(0, Math.round(Number(lead) || 0))
    create.mutate(
      {
        title: title.trim(),
        ...(message.trim() ? { message: message.trim() } : {}),
        scope,
        ...(scope === 'all' ? {} : { target: target.trim() }),
        starts_at: new Date(startsAt).toISOString(),
        ends_at: new Date(endsAt).toISOString(),
        freeze,
        announce_lead_minutes: leadMinutes,
      },
      {
        onSuccess: () => {
          setOpen(false)
          reset()
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) setOpenedAt(Date.now())
        if (!next) reset()
      }}
      size="md"
      trigger={
        <DialogTrigger render={<Button />}>
          <PlusGlassIcon className="size-5" aria-hidden="true" />
          {t('schedule')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('form.title')}</DialogTitle>
          <DialogDescription>
            {t('form.description', { zone })}
          </DialogDescription>
        </ModalHeader>
        <form onSubmit={submit} className="space-y-3">
          <RecommendFirstShell
            bare
            label={tx('maintenanceDialog.formLabel')}
            advancedOpen={advancedOpen}
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tx('maintenanceDialog.advanced')}
            onSubmit={() => undefined}
            recommended={
              <div className="space-y-3">
                <Field>
                  <FieldLabel htmlFor="mw-title">{t('form.name')}</FieldLabel>
                  <Input
                    id="mw-title"
                    required
                    maxLength={120}
                    value={title}
                    placeholder={t('form.namePlaceholder')}
                    onChange={(e) => {
                      setTitle(e.target.value)
                    }}
                  />
                </Field>
                <PresetCards
                  ariaLabel={tx('maintenanceDialog.when')}
                  value={preset}
                  onChange={choosePreset}
                  className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                  cards={PRESET_IDS.map((id) => ({
                    id,
                    label: tx(`maintenanceDialog.presets.${id}`),
                    caption:
                      id === 'custom' || !plans
                        ? tx('maintenanceDialog.presetCustomHint')
                        : tx(
                            id === 'tonight'
                              ? 'maintenanceDialog.presetTonight'
                              : 'maintenanceDialog.presetWeekend',
                            {
                              start: fmtStart(plans[id].startMs),
                              end: fmtEnd(plans[id].endMs),
                            },
                          ),
                  }))}
                />
              </div>
            }
            advanced={
              <div className="space-y-3">
                <Field>
                  <FieldLabel htmlFor="mw-message">
                    {t('form.message')}
                  </FieldLabel>
                  <Input
                    id="mw-message"
                    value={message}
                    onChange={(e) => {
                      setMessage(e.target.value)
                    }}
                  />
                </Field>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="mw-start">
                      {t('form.start')}
                    </FieldLabel>
                    <Input
                      id="mw-start"
                      type="datetime-local"
                      required
                      value={start}
                      onChange={(e) => {
                        setStart(e.target.value)
                        custom()
                      }}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="mw-end">{t('form.end')}</FieldLabel>
                    <Input
                      id="mw-end"
                      type="datetime-local"
                      required
                      value={end}
                      onChange={(e) => {
                        setEnd(e.target.value)
                        custom()
                      }}
                    />
                  </Field>
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="mw-scope">
                      {t('form.scope')}
                    </FieldLabel>
                    <Select
                      value={scope}
                      onValueChange={(v) => {
                        setScope(v as MaintenanceScope)
                      }}
                    >
                      <SelectTrigger id="mw-scope" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {SCOPES.map((s) => (
                          <SelectItem key={s} value={s}>
                            {t(`scopeName.${s}`)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                  {scope === 'all' ? null : (
                    <Field>
                      <FieldLabel htmlFor="mw-target">
                        {t('form.target')}
                      </FieldLabel>
                      <Input
                        id="mw-target"
                        required
                        value={target}
                        placeholder={t(`form.targetPlaceholder.${scope}`)}
                        onChange={(e) => {
                          setTarget(e.target.value)
                        }}
                      />
                    </Field>
                  )}
                </div>
                <Field>
                  <FieldLabel htmlFor="mw-lead">{t('form.lead')}</FieldLabel>
                  <Input
                    id="mw-lead"
                    inputMode="numeric"
                    value={lead}
                    onChange={(e) => {
                      setLead(e.target.value)
                      custom()
                    }}
                  />
                  <FieldDescription>{t('form.leadHint')}</FieldDescription>
                </Field>
                <Field orientation="horizontal">
                  <Switch
                    id="mw-freeze"
                    checked={freeze}
                    onCheckedChange={(v) => {
                      setFreeze(v)
                      custom()
                    }}
                  />
                  <FieldLabel htmlFor="mw-freeze">
                    {t('form.freeze')}
                  </FieldLabel>
                </Field>
              </div>
            }
          />
          {formError || create.isError ? (
            <Alert variant="destructive">
              <AlertDescription>
                {formError ?? create.error?.message}
              </AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
                reset()
              }}
            >
              {t('form.cancel')}
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {t('form.submit')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}
