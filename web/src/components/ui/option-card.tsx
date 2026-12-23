import { cn } from '@/lib/utils'

// One pick-one card look: hairline inset edge, accent tint and soft accent ring when selected.
// Hover lifts by shadow only; focus uses an outline so it never fights the inset ring.
export function optionCardClass(selected: boolean, className?: string) {
  return cn(
    'relative rounded-container text-left text-card-foreground shadow-(--glinr-elev-1) ring-1 ring-inset transition-shadow outline-none hover:shadow-(--glinr-elev-2) focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-state-accent motion-reduce:transition-none',
    selected
      ? 'bg-state-selected ring-state-accent/60'
      : 'bg-card ring-foreground/10',
    className,
  )
}

// ref: e0e130603a0e
