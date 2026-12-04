import { NativeSelect } from '@/components/ui/native-select'

export function HubSelect({
  label,
  value,
  allLabel,
  options,
  onChange,
}: Readonly<{
  label: string
  value: string
  allLabel: string
  options: readonly { value: string; label: string }[]
  onChange: (v: string) => void
}>) {
  return (
    <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
      {label}
      <NativeSelect
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{allLabel}</option>
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </NativeSelect>
    </label>
  )
}

// ref: b2fba1cf47a2
