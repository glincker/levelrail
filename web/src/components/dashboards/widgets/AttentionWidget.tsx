import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { hrefForTarget } from '@/components/shell/notifications'
import type { AttentionSeverity } from '@/lib/attention'
import { errorCause, shortError } from '@/lib/plainError'
import { cn } from '@/lib/utils'
import { useAttentionItems } from '@/queries/attention'
import { WidgetSkeleton } from './parts'

const MAX_ITEMS = 4

const SEVERITY = {
  critical: {
    Icon: CircleAlertGlassIcon,
    cls: 'text-tone-danger',
    row: 'border-l-tone-danger bg-tone-danger/10 hover:bg-tone-danger/15',
  },
  warning: {
    Icon: TriangleAlertGlassIcon,
    cls: 'text-tone-warning',
    row: 'border-l-tone-warning bg-tone-warning/10 hover:bg-tone-warning/15',
  },
  info: {
    Icon: InfoGlassIcon,
    cls: 'text-tone-info',
    row: 'border-l-tone-info bg-tone-info/10 hover:bg-tone-info/15',
  },
} as const satisfies Record<AttentionSeverity, unknown>

/** Open issues from the Status page, worst first. */
export function AttentionWidget() {
  const { t } = useTranslation('dashboards')
  const { items, isLoading } = useAttentionItems()
  if (isLoading) return <WidgetSkeleton />
  if (items.length === 0) {
    return (
      <p className="flex items-center gap-2 text-sm text-tone-success">
        <CircleCheckGlassIcon aria-hidden="true" className="size-5" />
        {t('fleet.attention.clear')}
      </p>
    )
  }
  return (
    <div className="space-y-2">
      <ul className="space-y-1.5 text-sm">
        {items.slice(0, MAX_ITEMS).map((i) => {
          const { Icon, cls, row } = SEVERITY[i.severity]
          // A title carrying a wrapped error chain keeps only the name on top.
          const chain = i.title.split(': ').length > 2
          const title = chain ? (i.title.split(': ')[0] ?? i.title) : i.title
          const raw = chain ? i.title : i.detail
          const cause = errorCause(raw)
          const detail = cause
            ? t(`fleet.attention.plain.${cause}`)
            : shortError(raw)
          return (
            <li key={i.id}>
              <Link
                to={hrefForTarget(i.target)}
                className={cn(
                  'flex items-start gap-2 rounded-md border-l-2 px-2 py-1.5 transition-colors focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none motion-reduce:transition-none',
                  row,
                )}
              >
                <Icon
                  aria-hidden="true"
                  className={cn('mt-0.5 size-4 shrink-0', cls)}
                />
                <span className="sr-only">
                  {t(`fleet.attention.${i.severity}`)}
                </span>
                <span className="min-w-0 wrap-anywhere">
                  <span className="block font-medium">{title}</span>
                  {detail ? (
                    <span className="block text-xs text-muted-foreground">
                      {detail}
                    </span>
                  ) : null}
                </span>
              </Link>
            </li>
          )
        })}
      </ul>
      <Link
        to="/status"
        className="text-xs text-muted-foreground hover:underline"
      >
        {items.length > MAX_ITEMS
          ? t('fleet.attention.more', { count: items.length - MAX_ITEMS })
          : t('fleet.attention.viewAll')}
      </Link>
    </div>
  )
}
