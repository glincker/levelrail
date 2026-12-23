import { Summary } from '@/components/ui/summary'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

export interface PresetOption {
  id: string
  name: string
  hint: string
  /** Small solid mark shown on the card. */
  visual: ReactNode
}

export interface PresetPickerProps {
  options: readonly PresetOption[]
  /** Selected option id, or null when the values match none (Custom). */
  selected: string | null
  disabled?: boolean
  onPick: (id: string) => void
  /** The preview for the current values. */
  preview?: ReactNode
  /** Advanced fields, collapsed unless the values are custom. */
  children?: ReactNode
  label: string
}

/** Tap-to-pick presets with numeric fields tucked into a Custom values section. */
export function PresetPicker({
  options,
  selected,
  disabled,
  onPick,
  preview,
  children,
  label,
}: PresetPickerProps) {
  const { t } = useTranslation('settingsKit')
  const groupId = useId()
  return (
    <div className="space-y-3">
      <div
        role="radiogroup"
        aria-label={label}
        className="grid grid-cols-2 gap-2 lg:grid-cols-5"
      >
        {options.map((o) => {
          const on = selected === o.id
          return (
            <button
              key={o.id}
              id={`${groupId}-${o.id}`}
              type="button"
              role="radio"
              aria-checked={on}
              disabled={disabled}
              onClick={() => onPick(o.id)}
              className={cn(
                'flex flex-col items-start gap-1.5 rounded-lg bg-muted p-3 text-left transition-colors hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50 motion-reduce:transition-none',
                on && 'bg-accent ring-2 ring-primary',
              )}
            >
              {o.visual}
              <span className="text-sm font-medium">{o.name}</span>
              <span className="text-sm text-muted-foreground">{o.hint}</span>
            </button>
          )
        })}
      </div>
      {preview}
      <details open={selected === null ? true : undefined} className="group">
        <Summary className="text-sm text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">
          {t('presets.customValues')}
          {selected === null ? (
            <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-foreground">
              {t('presets.custom')}
            </span>
          ) : null}
        </Summary>
        <div className="pt-3">{children}</div>
      </details>
    </div>
  )
}

// ref: 9a737020eebe
