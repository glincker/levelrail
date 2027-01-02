import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './select'

export interface Option {
  value: string
  label: string
}

/** OptionSelect is a single-value Select built from a list, with an optional placeholder for no choice. */
export function OptionSelect({
  id,
  value,
  onChange,
  options,
  placeholder,
  className,
  disabled,
  'aria-label': ariaLabel,
}: Readonly<{
  id?: string
  value: string
  onChange: (value: string) => void
  options: Option[]
  placeholder?: string
  className?: string
  disabled?: boolean
  'aria-label'?: string
}>) {
  return (
    <Select
      disabled={disabled}
      value={value || null}
      onValueChange={(next: string | null) => {
        onChange(next ?? '')
      }}
    >
      <SelectTrigger id={id} aria-label={ariaLabel} className={className}>
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

// ref: e8b4f107a6c7
