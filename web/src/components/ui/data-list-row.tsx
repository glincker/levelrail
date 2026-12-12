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
  wrapStatus,
}: {
  leading?: ReactNode
  title: ReactNode
  subtitle?: ReactNode
  status?: ReactNode
  actions?: ReactNode
  menu?: ReactNode
  className?: string
  /** Narrow screens: status chips drop to their own line under the title. */
  wrapStatus?: boolean
}) {
  return (
    <li
      data-slot="data-list-row"
      className={cn(
        'glinr-hairline flex items-center gap-3 px-1 py-2 first:border-t-0',
        wrapStatus && 'max-sm:flex-wrap',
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
      {status ? (
        <div
          className={cn(
            'shrink-0',
            wrapStatus && 'max-sm:order-last max-sm:basis-full max-sm:pl-11',
          )}
        >
          {status}
        </div>
      ) : null}
      {actions ? (
        <div className="flex shrink-0 items-center gap-1">{actions}</div>
      ) : null}
      {menu ? <div className="shrink-0">{menu}</div> : null}
    </li>
  )
}
