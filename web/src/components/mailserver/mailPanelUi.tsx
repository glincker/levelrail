import type { ReactNode } from 'react'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

export function MailSelect({
  value,
  onChange,
  options,
  ...trigger
}: {
  value: string
  onChange: (value: string) => void
  options: readonly { value: string; label: string }[]
  id?: string
  className?: string
  'aria-label'?: string
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(String(v ?? ''))}>
      <SelectTrigger {...trigger}>
        <SelectValue />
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

/** Wraps a control so a disabled state still explains itself on hover. */
export function Reason({
  why,
  children,
}: {
  why: string | undefined
  children: ReactNode
}) {
  return (
    <span title={why} className="inline-flex">
      {children}
    </span>
  )
}

export function PanelCard({
  label,
  title,
  children,
}: {
  label: string
  title: ReactNode
  children: ReactNode
}) {
  return (
    <section
      aria-label={label}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <h2 className="text-sm font-medium">{title}</h2>
      {children}
    </section>
  )
}
