import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'

export interface NamedTarget {
  value: string
  label: string
}

// A select by name; with no readable list it stays a plain id input.
export function NamedTargetField({
  options,
  value,
  onChange,
  placeholder,
  ...props
}: {
  options: NamedTarget[] | null
  value: string
  onChange: (value: string) => void
  placeholder: string
  id?: string
  className?: string
  disabled?: boolean
  'aria-label'?: string
  'aria-invalid'?: boolean
  inputPlaceholder?: string
}) {
  const { inputPlaceholder, ...field } = props
  if (!options?.length) {
    return (
      <Input
        {...field}
        value={value}
        placeholder={inputPlaceholder}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    )
  }
  const listed = value === '' || options.some((o) => o.value === value)
  return (
    <NativeSelect
      {...field}
      value={value}
      onChange={(e) => {
        onChange(e.target.value)
      }}
    >
      <option value="">{placeholder}</option>
      {listed ? null : <option value={value}>{value}</option>}
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </NativeSelect>
  )
}

// ref: 9cfe380de27c
