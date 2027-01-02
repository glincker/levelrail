// Visible progress through a guided dialog.
import { CheckGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'

export function StepTrail({
  label,
  steps,
  current,
}: {
  label: string
  steps: string[]
  current: number
}) {
  return (
    <ol
      aria-label={label}
      className="flex flex-wrap items-center gap-x-4 gap-y-2"
    >
      {steps.map((step, i) => (
        <li
          key={step}
          aria-current={i === current ? 'step' : undefined}
          className={cn(
            'flex items-center gap-2 text-sm',
            i === current ? 'font-semibold' : 'text-muted-foreground',
          )}
        >
          <span
            aria-hidden="true"
            className={cn(
              'grid size-6 place-items-center rounded-full text-xs font-semibold',
              i < current
                ? 'bg-primary/15 text-primary'
                : i === current
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted',
            )}
          >
            {i < current ? <CheckGlassIcon className="size-4" /> : i + 1}
          </span>
          {step}
        </li>
      ))}
    </ol>
  )
}

// ref: 96779108a3da
