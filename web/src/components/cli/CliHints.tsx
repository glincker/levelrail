import type { ReactNode } from 'react'
import { useId } from 'react'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { CommandBlock } from '../ui/code-block'
import { cn } from '@/lib/utils'

export interface CliHintItem {
  id: string
  label: string
  command: string
}

/** Compact, copyable CLI commands for the current view, with a short info line. */
export function CliHints({
  title,
  info,
  items,
  footer,
  className,
}: {
  title: string
  info?: ReactNode
  items: readonly CliHintItem[]
  footer?: ReactNode
  className?: string
}) {
  const headingId = useId()
  if (items.length === 0) return null
  return (
    <section
      aria-labelledby={headingId}
      data-testid="cli-hints"
      className={cn(
        'space-y-2.5 rounded-lg border border-border bg-card p-3',
        className,
      )}
    >
      <h2
        id={headingId}
        className="flex items-center gap-2 text-sm font-semibold text-foreground"
      >
        <TerminalGlassIcon size="1.1em" aria-hidden="true" />
        {title}
      </h2>
      {info ? <p className="text-xs text-muted-foreground">{info}</p> : null}
      <ul className="space-y-2">
        {items.map((item) => (
          <li key={item.id} className="space-y-1">
            <p className="text-xs font-medium text-muted-foreground">
              {item.label}
            </p>
            <CommandBlock
              code={item.command}
              label={item.label}
              wrap
              className="p-1.5 text-xs"
            />
          </li>
        ))}
      </ul>
      {footer ? <div className="text-xs">{footer}</div> : null}
    </section>
  )
}

// ref: d62cda841e1b
