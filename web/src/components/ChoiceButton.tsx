import type { ReactNode } from 'react'
import { SelectableCard } from './ui/selectable-card'
import { cn } from '@/lib/utils'

export function ChoiceButton({
  selected,
  onClick,
  children,
}: {
  selected: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <SelectableCard
      selected={selected}
      onSelect={onClick}
      className={cn(
        'py-1 pr-7 pl-2.5 text-sm',
        !selected && 'text-muted-foreground',
      )}
    >
      {children}
    </SelectableCard>
  )
}
