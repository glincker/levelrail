import { NativeSelect } from '@/components/ui/native-select'
import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

export interface RuleSelectOption {
  value: string
  label: string
}

/** RuleSelect is the one native select style shared by the rule builder and the firewall toolbars. */
export function RuleSelect({
  options,
  placeholder,
  className,
  ...props
}: Omit<ComponentProps<'select'>, 'children'> & {
  options: RuleSelectOption[]
  placeholder?: string
}) {
  return (
    <NativeSelect
      {...props}
      className={cn('min-w-0 aria-invalid:border-destructive', className)}
    >
      {placeholder !== undefined ? (
        <option value="" disabled>
          {placeholder}
        </option>
      ) : null}
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </NativeSelect>
  )
}
