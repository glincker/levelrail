import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/ui/info-tip'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import {
  DAY,
  formatSpan,
  HOUR,
  inRange,
  MINUTE,
  type Range,
} from './policyModel'

const UNITS = { minutes: MINUTE, hours: HOUR, days: DAY }
type Unit = keyof typeof UNITS

function chipClass(selected: boolean) {
  return cn(
    'inline-flex h-8 cursor-pointer items-center rounded-full px-3 text-sm transition-colors max-sm:h-10 has-focus-visible:outline-2 has-focus-visible:outline-offset-1 has-focus-visible:outline-state-accent motion-reduce:transition-none',
    selected
      ? 'bg-state-selected font-semibold text-foreground ring-1 ring-state-accent/60 ring-inset'
      : 'bg-(--glinr-surface-sunken) text-muted-foreground hover:text-foreground',
  )
}

function split(value: number, units: Unit[]): { amount: string; unit: Unit } {
  const unit =
    [...units].reverse().find((u) => value > 0 && value % UNITS[u] === 0) ??
    units[0] ??
    'hours'
  return { amount: value > 0 ? String(value / UNITS[unit]) : '', unit }
}

/** A duration as one tap presets, with a number and a unit for anything else. Never free text like "30m". */
export function DurationChips({
  label,
  info,
  value,
  onChange,
  presets,
  range,
  offLabel,
  units = ['minutes', 'hours', 'days'],
}: {
  label: string
  info: string
  /** Milliseconds; 0 is off, NaN an unfinished custom value. */
  value: number
  onChange: (value: number) => void
  presets: number[]
  range: Range
  /** Offers "off" as the first choice when given. */
  offLabel?: string
  units?: Unit[]
}) {
  const { t, i18n } = useTranslation('sso')
  const id = useId()
  const choices = offLabel === undefined ? presets : [0, ...presets]
  const [picked, setPicked] = useState(false)
  const [text, setText] = useState(() => split(value, units))
  const custom = picked || !choices.includes(value)
  const invalid = custom && !inRange(value, range, offLabel !== undefined)
  const optional = offLabel !== undefined
  // A profile can change the value from outside; the fields follow it unless they are being typed in.
  const shown = Number.isNaN(value)
    ? text
    : Number(text.amount) * UNITS[text.unit] === value
      ? text
      : split(value, units)

  function edit(next: { amount: string; unit: Unit }) {
    setText(next)
    const amount = Number(next.amount)
    onChange(
      next.amount.trim() === '' || !Number.isInteger(amount) || amount <= 0
        ? Number.NaN
        : amount * UNITS[next.unit],
    )
  }

  return (
    <fieldset className="min-w-0 space-y-2">
      <legend className="flex items-center gap-1 text-sm font-medium">
        {label}
        <InfoTip label={t('policy.form.about', { name: label })}>
          {info}
        </InfoTip>
      </legend>
      <div className="flex flex-wrap items-center gap-1.5">
        {choices.map((choice) => (
          <label
            key={choice}
            className={chipClass(!custom && value === choice)}
          >
            <input
              type="radio"
              name={id}
              className="sr-only"
              checked={!custom && value === choice}
              onChange={() => {
                setPicked(false)
                onChange(choice)
              }}
            />
            {choice === 0 ? offLabel : formatSpan(choice, i18n.language)}
          </label>
        ))}
        <label className={chipClass(custom)}>
          <input
            type="radio"
            name={id}
            className="sr-only"
            checked={custom}
            onChange={() => {
              setPicked(true)
              setText(split(value, units))
              if (value === 0) onChange(Number.NaN)
            }}
          />
          {t('policy.form.custom')}
        </label>
        {custom ? (
          <span className="flex items-center gap-1.5">
            <Input
              type="number"
              inputMode="numeric"
              min={1}
              step={1}
              className="w-20 tabular-nums"
              aria-label={t('policy.form.amount', { name: label })}
              aria-invalid={invalid || undefined}
              aria-describedby={invalid ? `${id}-error` : undefined}
              value={shown.amount}
              onChange={(e) => edit({ ...shown, amount: e.target.value })}
            />
            {units.length > 1 ? (
              <Select<string>
                value={shown.unit}
                onValueChange={(next: string | null) => {
                  const unit = units.find((u) => u === next)
                  if (unit) edit({ ...shown, unit })
                }}
              >
                <SelectTrigger
                  className="w-28"
                  aria-label={t('policy.form.unit', { name: label })}
                >
                  <SelectValue>
                    {t(`policy.form.units.${shown.unit}`)}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {units.map((unit) => (
                    <SelectItem key={unit} value={unit}>
                      {t(`policy.form.units.${unit}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <span className="text-sm text-muted-foreground">
                {t(`policy.form.units.${shown.unit}`)}
              </span>
            )}
          </span>
        ) : null}
      </div>
      {invalid ? (
        <p id={`${id}-error`} role="alert" className="text-xs text-tone-danger">
          {t(optional ? 'policy.form.rangeOrOff' : 'policy.form.range', {
            min: formatSpan(range.min, i18n.language),
            max: formatSpan(range.max, i18n.language),
            off: offLabel,
          })}
        </p>
      ) : null}
    </fieldset>
  )
}
