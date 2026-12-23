import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import type { Outcome } from './areaFailure'

const TEXT = {
  stays: 'zones.failure.stays',
  goesToo: 'zones.area.goesToo',
  moves: 'zones.failure.movesTo',
}

export function OutcomeList({ items }: { items: Outcome[] }) {
  const t = useUntypedNamespaceT('canvas')
  if (items.length === 0) return null
  return (
    <ul className="space-y-1">
      {items.map((o) => (
        <li
          key={o.key}
          className="flex flex-wrap items-baseline justify-between gap-2 rounded-lg border border-border px-3 py-1.5"
        >
          <span className="font-medium">{o.name}</span>
          <span
            className={cn(
              o.state === 'moves'
                ? 'text-muted-foreground'
                : 'text-destructive',
            )}
          >
            {t(TEXT[o.state], { name: o.detail, reason: o.detail })}
          </span>
        </li>
      ))}
    </ul>
  )
}

// ref: e15ee2d4114f
