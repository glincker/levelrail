import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SlidersHorizontalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useUpdateAlertRule } from '../queries/alerts'
import { useNotificationChannelsOptional } from '../queries/notificationChannels'
import type { AlertRule } from '../types/alerts'
import type { Severity } from '../types/alertNoise'

const SEVERITIES: Severity[] = ['info', 'warning', 'critical']
const NO_CHANNEL = 'none'
// Mirrors the API's runbook length limit.
const RUNBOOK_MAX = 1000
const GO_DURATION = /^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/

// The API returns Go durations such as 15m0s or 1h0m0s; the field edits whole minutes.
function durationMinutes(d: string): number {
  const h = /(\d+)h/.exec(d)
  const m = /(\d+)m(?!s)/.exec(d)
  return Number(h?.[1] ?? 0) * 60 + Number(m?.[1] ?? 0)
}

function parseLabels(raw: string): Record<string, string> | undefined {
  const out: Record<string, string> = {}
  for (const part of raw.split(',')) {
    const [k, ...rest] = part.split('=')
    const key = k?.trim()
    if (key && rest.length > 0) out[key] = rest.join('=').trim()
  }
  return Object.keys(out).length > 0 ? out : undefined
}

// Per-rule noise control: severity, how many consecutive failing ticks
// before firing, and when a rule counts as flapping. Blank numeric
// fields fall back to the control plane defaults.
export function RuleNoiseDialog({
  appName,
  rule,
}: {
  appName: string
  rule: AlertRule
}) {
  const [open, setOpen] = useState(false)
  const [severity, setSeverity] = useState<Severity>(rule.severity ?? 'warning')
  const [consecutive, setConsecutive] = useState(
    String(rule.consecutive_failures ?? ''),
  )
  const [flapThreshold, setFlapThreshold] = useState(
    String(rule.flap_threshold ?? ''),
  )
  const [flapWindow, setFlapWindow] = useState(rule.flap_window ?? '')
  const [labels, setLabels] = useState(
    Object.entries(rule.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', '),
  )
  const { t } = useTranslation('alertEscalation')
  const channels = useNotificationChannelsOptional().data ?? []
  const [escChannel, setEscChannel] = useState(
    rule.escalate_channel_id || NO_CHANNEL,
  )
  const [escMinutes, setEscMinutes] = useState(
    rule.escalate_after ? String(durationMinutes(rule.escalate_after)) : '',
  )
  const { t: tr } = useTranslation('alertRunbook')
  const [runbook, setRunbook] = useState(rule.runbook ?? '')
  const [formError, setFormError] = useState('')
  const update = useUpdateAlertRule(appName)

  function submit() {
    const consecutiveN = consecutive === '' ? 0 : Number(consecutive)
    const flapN = flapThreshold === '' ? 0 : Number(flapThreshold)
    if (
      !Number.isInteger(consecutiveN) ||
      !Number.isInteger(flapN) ||
      consecutiveN < 0 ||
      flapN < 0
    ) {
      setFormError(t('noise.countsInvalid'))
      return
    }
    if (flapWindow !== '' && !GO_DURATION.test(flapWindow)) {
      setFormError(t('noise.windowInvalid'))
      return
    }
    const minutes = escMinutes === '' ? 0 : Number(escMinutes)
    if (!Number.isInteger(minutes) || minutes < 0) {
      setFormError(t('invalidAfter'))
      return
    }
    if ((escChannel === NO_CHANNEL) !== (minutes === 0)) {
      setFormError(t('needBoth'))
      return
    }
    if (runbook.trim().length > RUNBOOK_MAX) {
      setFormError(tr('tooLong', { max: RUNBOOK_MAX }))
      return
    }
    setFormError('')
    update.mutate(
      {
        id: rule.id,
        req: {
          severity,
          labels: parseLabels(labels) ?? {},
          consecutive_failures: consecutiveN,
          flap_threshold: flapN,
          flap_window: flapWindow,
          escalate_channel_id: escChannel === NO_CHANNEL ? '' : escChannel,
          escalate_after: minutes > 0 ? `${minutes}m` : '',
          runbook: runbook.trim(),
        },
      },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: t('noise.saved', { name: rule.name }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        aria-label={t('noise.openLabel', { name: rule.name })}
        onClick={() => {
          setOpen(true)
        }}
      >
        <SlidersHorizontalGlassIcon className="size-5" aria-hidden="true" />
        {t('noise.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('noise.title', { name: rule.name })}
        subtitle={t('noise.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          <div className="space-y-3">
            <Field>
              <FieldLabel htmlFor="noise-severity">
                {t('noise.severity')}
              </FieldLabel>
              <Select
                value={severity}
                onValueChange={(v) => {
                  setSeverity(v as Severity)
                }}
              >
                <SelectTrigger id="noise-severity" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SEVERITIES.map((s) => (
                    <SelectItem key={s} value={s}>
                      {t(`noise.${s}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="noise-consecutive">
                {t('noise.consecutive')}
              </FieldLabel>
              <Input
                id="noise-consecutive"
                inputMode="numeric"
                placeholder={t('noise.defaultPlaceholder')}
                value={consecutive}
                onChange={(e) => {
                  setConsecutive(e.target.value)
                }}
              />
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field>
                <FieldLabel htmlFor="noise-flap">
                  {t('noise.flapping')}
                </FieldLabel>
                <Input
                  id="noise-flap"
                  inputMode="numeric"
                  placeholder={t('noise.defaultPlaceholder')}
                  value={flapThreshold}
                  onChange={(e) => {
                    setFlapThreshold(e.target.value)
                  }}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="noise-flap-window">
                  {t('noise.within')}
                </FieldLabel>
                <Input
                  id="noise-flap-window"
                  placeholder={t('noise.windowPlaceholder')}
                  value={flapWindow}
                  onChange={(e) => {
                    setFlapWindow(e.target.value)
                  }}
                />
              </Field>
            </div>
            <Field>
              <FieldLabel htmlFor="noise-labels">
                {t('noise.labels')}
              </FieldLabel>
              <Input
                id="noise-labels"
                placeholder="team=core, env=prod"
                value={labels}
                onChange={(e) => {
                  setLabels(e.target.value)
                }}
              />
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field>
                <FieldLabel htmlFor="noise-escalate-channel">
                  {t('channelLabel')}
                </FieldLabel>
                <Select
                  value={escChannel}
                  onValueChange={(v) => {
                    setEscChannel(v ?? NO_CHANNEL)
                  }}
                >
                  <SelectTrigger id="noise-escalate-channel">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NO_CHANNEL}>
                      {t('channelNone')}
                    </SelectItem>
                    {channels
                      .filter((c) => c.id !== rule.channel_id)
                      .map((c) => (
                        <SelectItem key={c.id} value={c.id}>
                          {c.name}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel htmlFor="noise-escalate-after">
                  {t('afterLabel')}
                </FieldLabel>
                <Input
                  id="noise-escalate-after"
                  inputMode="numeric"
                  placeholder="15"
                  value={escMinutes}
                  onChange={(e) => {
                    setEscMinutes(e.target.value)
                  }}
                />
              </Field>
            </div>
            <p className="text-xs text-muted-foreground">{t('afterHint')}</p>
            <Field>
              <FieldLabel htmlFor="noise-runbook">
                {tr('fieldLabel')}
              </FieldLabel>
              <Input
                id="noise-runbook"
                placeholder={tr('fieldPlaceholder')}
                value={runbook}
                onChange={(e) => {
                  setRunbook(e.target.value)
                }}
              />
            </Field>
            <p className="text-xs text-muted-foreground">{tr('fieldHint')}</p>
            {formError || update.isError ? (
              <p role="alert" className="text-sm text-destructive">
                {formError || update.error?.message}
              </p>
            ) : null}
          </div>
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('noise.cancel')}
            </Button>
            <Button type="button" disabled={update.isPending} onClick={submit}>
              {update.isPending ? t('noise.saving') : t('noise.save')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
