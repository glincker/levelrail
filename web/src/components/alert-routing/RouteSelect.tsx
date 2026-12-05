import { useId } from 'react'
import { NativeSelect } from '@/components/ui/native-select'

export function RouteSelect({
  label,
  value,
  onChange,
  empty,
  options,
  disabled,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  empty?: string
  options: { value: string; label: string }[]
  disabled?: boolean
}) {
  const id = useId()
  const missing = value !== '' && !options.some((o) => o.value === value)
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <label htmlFor={id} className="text-xs font-medium">
        {label}
      </label>
      <NativeSelect
        id={id}
        value={value}
        disabled={disabled}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        {empty !== undefined && <option value="">{empty}</option>}
        {missing && <option value={value}>{value}</option>}
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </NativeSelect>
    </div>
  )
}

// ref: 939769db9f1b
