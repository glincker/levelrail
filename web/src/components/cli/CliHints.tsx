import type { ReactNode } from 'react'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { CommandBlock } from '../ui/code-block'
import { cn } from '@/lib/utils'

export interface CliHintItem {
  id: string
  label: string
  command: string
}

/** A small terminal toggle that opens the view's copyable CLI commands in a popover, taking no layout width. */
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
  if (items.length === 0) return null
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={title}
            title={title}
            data-testid="cli-hints-toggle"
            className={cn('shrink-0', className)}
          />
        }
      >
        <TerminalGlassIcon size="1.2em" aria-hidden="true" />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        scrim={false}
        data-testid="cli-hints"
        className="w-[min(34rem,calc(100vw-1.5rem))] max-h-[min(32rem,80dvh)] overflow-y-auto"
      >
        <PopoverTitle className="flex items-center gap-2 text-sm font-semibold text-foreground">
          <TerminalGlassIcon size="1.1em" aria-hidden="true" />
          {title}
        </PopoverTitle>
        {info ? (
          <PopoverDescription className="text-xs">{info}</PopoverDescription>
        ) : null}
        <ul className="space-y-2">
          {items.map((item) => (
            <li key={item.id} className="space-y-1">
              <p className="text-xs font-medium text-muted-foreground">
                {item.label}
              </p>
              <CommandBlock
                code={item.command}
                label={item.label}
                className="p-1.5 text-xs"
              />
            </li>
          ))}
        </ul>
        {footer ? <div className="text-xs">{footer}</div> : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: d62cda841e1b
