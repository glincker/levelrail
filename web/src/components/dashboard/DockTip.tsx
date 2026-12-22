import type { ReactElement } from 'react'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

/** The dock's tooltip around any trigger that forwards its props. */
export function DockTip({
  label,
  children,
}: {
  label: string
  children: ReactElement
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent side="bottom" variant="card">
        {label}
      </TooltipContent>
    </Tooltip>
  )
}

// ref: 7eedfda0724e
