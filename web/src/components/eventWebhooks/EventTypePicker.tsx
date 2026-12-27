import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'

function parse(value: string): string[] {
  return value
    .split(',')
    .map((v) => v.trim())
    .filter(Boolean)
}

// The value stays comma text so the text field fallback and the request body are unchanged.
export function EventTypePicker({
  types,
  value,
  onChange,
}: {
  types: string[]
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation('eventWebhooks')
  const selected = parse(value)
  // Saved families or retired types stay listed even after they are unticked.
  const [initial] = useState(() => parse(value))
  const unknown = initial.filter((v) => !types.includes(v))

  const groups = new Map<string, string[]>()
  for (const type of types) {
    const prefix = type.split('.')[0] ?? type
    groups.set(prefix, [...(groups.get(prefix) ?? []), type])
  }

  function toggle(type: string, on: boolean) {
    const next = on ? [...selected, type] : selected.filter((v) => v !== type)
    onChange(next.join(', '))
  }

  function option(type: string) {
    return (
      <label key={type} className="flex items-center gap-2 text-sm">
        <Checkbox
          aria-label={type}
          checked={selected.includes(type)}
          onCheckedChange={(v) => {
            toggle(type, v === true)
          }}
        />
        <span className="break-all font-mono text-xs">{type}</span>
      </label>
    )
  }

  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{t('form.events')}</legend>
      <p className="text-xs text-muted-foreground" aria-live="polite">
        {selected.length === 0
          ? t('picker.all')
          : t('picker.selected', { total: selected.length })}
      </p>
      <div className="max-h-56 space-y-3 overflow-y-auto rounded-md border p-2">
        {unknown.length > 0 ? (
          <div className="space-y-1">
            <p className="text-xs font-medium">{t('picker.other')}</p>
            {unknown.map(option)}
          </div>
        ) : null}
        {[...groups].map(([prefix, list]) => (
          <div key={prefix} className="space-y-1">
            <p className="text-xs font-medium text-muted-foreground">
              {prefix}
            </p>
            <div className="grid gap-1 sm:grid-cols-2">{list.map(option)}</div>
          </div>
        ))}
      </div>
    </fieldset>
  )
}

// ref: a47ef71c1d43
