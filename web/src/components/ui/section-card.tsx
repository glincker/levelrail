import { useId, type ReactNode } from 'react'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { DisclosurePanel, useDisclosure } from './inline-disclosure'

/**
 * SectionCard is a glinr-surface panel: icon or logo slot, title, one-line description,
 * an info tip slot, actions, and optional collapse (`collapsible`, `persistKey`, `toggleLabel`).
 */
export function SectionCard({
  icon,
  title,
  description,
  help,
  actions,
  collapsible = false,
  defaultOpen = true,
  persistKey,
  toggleLabel,
  className,
  children,
}: {
  icon?: ReactNode
  title: ReactNode
  description?: ReactNode
  /** Usually an InfoTip; keeps long text out of the card body. */
  help?: ReactNode
  actions?: ReactNode
  collapsible?: boolean
  defaultOpen?: boolean
  persistKey?: string
  /** Accessible name of the collapse button, required when collapsible. */
  toggleLabel?: string
  className?: string
  children?: ReactNode
}) {
  const titleId = useId()
  const panelId = useId()
  const { open, toggle } = useDisclosure(defaultOpen, persistKey)
  const shown = !collapsible || open
  return (
    <section
      data-slot="section-card"
      aria-labelledby={titleId}
      className={cn(
        'glinr-surface flex flex-col gap-3 p-(--glinr-card-pad)',
        className,
      )}
    >
      <header className="flex items-start gap-2">
        {icon ? (
          <span
            aria-hidden="true"
            className="mt-0.5 flex size-6 shrink-0 items-center justify-center text-muted-foreground"
          >
            {icon}
          </span>
        ) : null}
        <div className="min-w-0 flex-1">
          <h2 id={titleId} className="glinr-panel-header">
            <span className="truncate">{title}</span>
            {help}
          </h2>
          {description ? (
            <p className="truncate text-sm text-muted-foreground">
              {description}
            </p>
          ) : null}
        </div>
        {actions ? (
          <div className="flex shrink-0 items-center gap-2">{actions}</div>
        ) : null}
        {collapsible ? (
          <button
            type="button"
            aria-expanded={open}
            aria-controls={panelId}
            aria-label={toggleLabel}
            onClick={toggle}
            className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronDownGlassIcon
              aria-hidden="true"
              className={cn(
                'size-4 transition-transform motion-reduce:transition-none',
                !open && '-rotate-90',
              )}
            />
          </button>
        ) : null}
      </header>
      {children ? (
        collapsible ? (
          <DisclosurePanel id={panelId} open={shown}>
            {children}
          </DisclosurePanel>
        ) : (
          <div>{children}</div>
        )
      ) : null}
    </section>
  )
}
