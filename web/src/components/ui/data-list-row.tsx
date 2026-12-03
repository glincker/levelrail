import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

/**
 * DataListRow is one list line: leading icon or logo, title, one-line subtitle, trailing status chip,
 * trailing actions, and an `menu` slot (overflow menu) that is the only place destructive actions go.
 */
export function DataListRow({
  leading,
  title,
  subtitle,
  status,
  actions,
  menu,
  className,
}: {
  leading?: ReactNode
  title: ReactNode
  subtitle?: ReactNode
  status?: ReactNode
  actions?: ReactNode
  menu?: ReactNode
  className?: string
}) {
  return (
    <li
      data-slot="data-list-row"
      className={cn(
        'glinr-hairline flex items-center gap-3 px-1 py-2 first:border-t-0',
        className,
      )}
    >
      {leading ? (
        <span className="flex size-8 shrink-0 items-center justify-center text-muted-foreground">
          {leading}
        </span>
      ) : null}
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{title}</div>
        {subtitle ? (
          <div className="truncate text-xs text-muted-foreground">
            {subtitle}
          </div>
        ) : null}
      </div>
      {status ? <div className="shrink-0">{status}</div> : null}
      {actions ? (
        <div className="flex shrink-0 items-center gap-1">{actions}</div>
      ) : null}
      {menu ? <div className="shrink-0">{menu}</div> : null}
    </li>
  )
}
