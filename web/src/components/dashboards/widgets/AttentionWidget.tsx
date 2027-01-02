import { lazy, Suspense } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { hrefForTarget } from '@/components/shell/notifications'
import { WebhookSecretHost } from '@/components/status/actions/RotateWebhookAction'
import type { AttentionSeverity } from '@/lib/attention'
import { errorCause, shortError } from '@/lib/plainError'
import { cn } from '@/lib/utils'
import { useAttentionItems } from '@/queries/attention'
import { WidgetSkeleton } from './parts'

const MAX_ITEMS = 4

// Lazy: the fix registry is large and most dashboards have nothing to fix.
const ItemFixAction = lazy(() =>
  import('@/components/status/actions/ItemFixAction').then((m) => ({
    default: m.ItemFixAction,
  })),
)

const SEVERITY = {
  critical: {
    Icon: CircleAlertGlassIcon,
    cls: 'text-tone-danger',
    row: 'bg-tone-danger/10 hover:bg-tone-danger/15',
  },
  warning: {
    Icon: TriangleAlertGlassIcon,
    cls: 'text-tone-warning',
    row: 'bg-tone-warning/10 hover:bg-tone-warning/15',
  },
  info: {
    Icon: InfoGlassIcon,
    cls: 'text-tone-info',
    row: 'bg-tone-info/10 hover:bg-tone-info/15',
  },
} as const satisfies Record<AttentionSeverity, unknown>

/** Open issues from the Status page, worst first. */
export function AttentionWidget() {
  // The host stays mounted when the fixed row drops, so a new secret survives.
  return (
    <WebhookSecretHost>
      <AttentionList />
    </WebhookSecretHost>
  )
}

function AttentionList() {
  const { t } = useTranslation('dashboards')
  const { t: td } = useTranslation('dashboard')
  const { t: tc } = useTranslation('common')
  const { items, isLoading, incomplete, refresh } = useAttentionItems()
  if (isLoading) return <WidgetSkeleton />
  const partial = incomplete ? (
    <div className="flex flex-wrap items-center gap-2">
      <p role="alert" className="text-sm text-tone-warning">
        {td('strip.unchecked')}
      </p>
      <Button type="button" size="sm" variant="outline" onClick={refresh}>
        {tc('routeError.unreachable.retry')}
      </Button>
    </div>
  ) : null
  if (items.length === 0) {
    if (partial) return partial
    return (
      <p className="flex items-center gap-2 text-sm text-tone-success">
        <CircleCheckGlassIcon aria-hidden="true" className="size-5" />
        {t('fleet.attention.clear')}
      </p>
    )
  }
  return (
    <div className="space-y-2">
      {partial}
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
            <li
              key={i.id}
              className={cn(
                'flex flex-wrap items-center gap-x-2 rounded-md transition-colors motion-reduce:transition-none',
                row,
              )}
            >
              <Link
                to={hrefForTarget(i.target)}
                className="flex min-w-0 flex-1 items-start gap-2 rounded-md px-2 py-1.5 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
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
              <div className="ml-auto flex shrink-0 flex-wrap items-center gap-2 pr-2 empty:hidden">
                <Suspense fallback={null}>
                  <ItemFixAction item={i} />
                </Suspense>
              </div>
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
