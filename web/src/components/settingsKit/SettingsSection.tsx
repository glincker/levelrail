import { useId, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

export interface SettingsSectionProps {
  id?: string
  icon: ReactNode
  title: string
  description?: string
  /** Live state for the whole group, such as a StatusPill. */
  status?: ReactNode
  actions?: ReactNode
  className?: string
  children: ReactNode
}

/** A titled group of SettingRow items in one bordered list, icon and live state in the header. */
export function SettingsSection({
  id,
  icon,
  title,
  description,
  status,
  actions,
  className,
  children,
}: SettingsSectionProps) {
  const headingId = useId()
  return (
    <section
      id={id}
      aria-labelledby={headingId}
      className={cn('scroll-mt-20 space-y-2', className)}
    >
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span
          aria-hidden="true"
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/50 text-foreground"
        >
          {icon}
        </span>
        <div className="min-w-0 flex-1">
          <h2
            id={headingId}
            className="text-sm font-semibold leading-tight text-foreground"
          >
            {title}
          </h2>
          {description ? (
            <p className="truncate text-xs text-muted-foreground">
              {description}
            </p>
          ) : null}
        </div>
        {status || actions ? (
          <div className="flex shrink-0 items-center gap-2">
            {status}
            {actions}
          </div>
        ) : null}
      </header>
      <div className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-card">
        {children}
      </div>
    </section>
  )
}

// ref: 5048596af58f
