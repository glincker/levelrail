import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleMinusGlassIcon } from '@thesvg/ui-react'

export interface Step {
  key: string
  label: string
  done: boolean
  /** What to do next; shown while the step is not done. */
  next?: ReactNode
}

export function StepList({
  steps,
  label,
}: Readonly<{ steps: Step[]; label: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <ol className="grid gap-1.5 text-sm" aria-label={label}>
      {steps.map((s, i) => (
        <li key={s.key} className="flex flex-wrap items-center gap-2">
          {s.done ? (
            <CircleCheckGlassIcon className="size-4 text-tone-success" />
          ) : (
            <CircleMinusGlassIcon className="size-4 text-muted-foreground" />
          )}
          <span>
            {i + 1}. {s.label}
          </span>
          <span className="sr-only">
            {t(s.done ? 'progress.done' : 'progress.todo')}
          </span>
          {s.done ? null : (
            <span className="text-sm text-muted-foreground">{s.next}</span>
          )}
        </li>
      ))}
    </ol>
  )
}
