import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { KIND_ICON } from '@/components/schedules/kinds'
import { targetRoute } from '@/components/schedules/runs'
import { formatDateTime } from '@/lib/formatDate'
import { useScheduleOverview } from '@/queries/schedules'
import { Muted, WidgetSkeleton } from './parts'

const NEXT_ROWS = 5

/** The next scheduled runs; the server already leaves out disabled schedules. */
export function UpNextWidget() {
  const { t } = useTranslation('dashboards')
  const { t: ts } = useTranslation('schedules')
  const q = useScheduleOverview()
  if (q.isLoading) return <WidgetSkeleton />
  if (q.error || !q.data) return <Muted>{t('fleet.loadFailed')}</Muted>
  const rows = q.data.items.slice(0, NEXT_ROWS)
  if (rows.length === 0) return <Muted>{t('fleet.upNext.empty')}</Muted>
  return (
    <ul className="space-y-1.5 text-sm">
      {rows.map((e, i) => {
        const Icon = KIND_ICON[e.kind]
        const route = targetRoute(e.resource_type)
        const [target] = e.targets
        const names = e.targets.join(', ') || e.label || ''
        return (
          <li
            key={`${e.kind}-${e.at}-${i}`}
            className="flex items-center gap-2"
          >
            <Icon aria-hidden="true" className="size-4 shrink-0" />
            <span className="flex min-w-0 flex-1 gap-1">
              <span className="shrink-0">{ts(`kinds.${e.kind}`)}</span>
              {route && target && e.targets.length === 1 ? (
                <TruncatedText
                  as={Link}
                  text={target}
                  tagProps={{ to: route, params: { name: target } }}
                  className="rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
                />
              ) : (
                <TruncatedText text={names} />
              )}
            </span>
            <span className="shrink-0 text-xs text-muted-foreground">
              {formatDateTime(new Date(e.at), {
                dateStyle: 'short',
                timeStyle: 'short',
              })}
            </span>
          </li>
        )
      })}
    </ul>
  )
}
