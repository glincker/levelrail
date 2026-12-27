import type { ReactNode } from 'react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import {
  HEALTH_TONE,
  TONE_DOT,
  TONE_TEXT,
  type HealthFilter,
  type TimelineItem,
} from './certHealth'
import { ClipReveal } from '@/components/ui/ClipReveal'

const MONTHS = 12

// Column 0 holds expired items, 1..12 the next months, 13 anything later.
function columnOf(notAfter: string, now: Date): number {
  const d = new Date(notAfter)
  if (d.getTime() < now.getTime()) return 0
  const diff =
    (d.getFullYear() - now.getFullYear()) * 12 + d.getMonth() - now.getMonth()
  return Math.min(MONTHS + 1, diff + 1)
}

const MAX_DOTS = 3

/**
 * Next twelve months as columns of markers, health counts that filter, and the
 * one item that needs attention first with its fix.
 */
export function CertTimeline({
  items,
  active,
  onFilter,
  onOpen,
  unused,
  fix,
}: {
  items: readonly TimelineItem[]
  active: HealthFilter | null
  onFilter: (next: HealthFilter | null) => void
  onOpen: (id: string) => void
  /** Count of certificates serving no host, shown as a filter when given. */
  unused?: number
  /** Action for the most urgent item, e.g. renew or replace. */
  fix?: (item: TimelineItem) => ReactNode
}) {
  const { t, i18n } = useTranslation('https')
  const [now] = useState(() => new Date())
  const columns: TimelineItem[][] = Array.from({ length: MONTHS + 2 }, () => [])
  for (const item of [...items].sort((a, b) => a.days - b.days)) {
    columns[columnOf(item.notAfter, now)]?.push(item)
  }
  const month = new Intl.DateTimeFormat(i18n.language, { month: 'short' })
  const labelOf = (i: number) =>
    i === 0
      ? t('certHub.timeline.expired')
      : i === MONTHS + 1
        ? t('certHub.timeline.later')
        : month.format(new Date(now.getFullYear(), now.getMonth() + i - 1, 1))
  // Phones give each of the 14 columns about 20px: one letter or a sign.
  const narrow = new Intl.DateTimeFormat(i18n.language, { month: 'narrow' })
  const shortLabelOf = (i: number) =>
    i === 0
      ? '!'
      : i === MONTHS + 1
        ? '+'
        : narrow.format(new Date(now.getFullYear(), now.getMonth() + i - 1, 1))
  const counts: Record<HealthFilter, number> = {
    expired: items.filter((i) => i.health === 'expired').length,
    expiring: items.filter((i) => i.health === 'expiring').length,
    healthy: items.filter((i) => i.health === 'healthy').length,
    unused: unused ?? 0,
  }
  const buckets: HealthFilter[] =
    unused === undefined
      ? ['healthy', 'expiring', 'expired']
      : ['healthy', 'expiring', 'expired', 'unused']
  const urgent = items
    .filter((i) => i.health !== 'healthy')
    .sort((a, b) => a.days - b.days)[0]

  return (
    <section
      aria-label={t('certHub.timeline.label')}
      className="space-y-2.5 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div
          role="group"
          aria-label={t('certHub.timeline.filterLabel')}
          className="flex flex-wrap gap-1.5"
        >
          {buckets.map((b) => {
            const pressed = active === b
            return (
              <button
                key={b}
                type="button"
                aria-pressed={pressed}
                disabled={counts[b] === 0 && !pressed}
                onClick={() => {
                  onFilter(pressed ? null : b)
                }}
                className={cn(
                  'inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50 motion-reduce:transition-none',
                  pressed
                    ? 'border-state-accent bg-state-selected font-semibold text-foreground'
                    : 'border-border text-muted-foreground hover:text-foreground',
                )}
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    'size-1.5 rounded-full',
                    TONE_DOT[HEALTH_TONE[b]],
                  )}
                />
                {t(`certHub.timeline.health.${b}`)}
                <span className="tabular-nums">{counts[b]}</span>
              </button>
            )
          })}
        </div>
        {urgent ? (
          <div
            className={cn(
              'flex min-w-0 flex-1 items-center justify-end gap-2 text-xs',
              TONE_TEXT[HEALTH_TONE[urgent.health]],
            )}
          >
            <TriangleAlertGlassIcon size="1.1em" aria-hidden="true" />
            <button
              type="button"
              onClick={() => {
                onOpen(urgent.id)
              }}
              className="min-w-0 truncate rounded font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
            >
              <ClipReveal
                text={
                  urgent.health === 'expired'
                    ? t('certHub.timeline.urgentExpired', { name: urgent.name })
                    : t('certHub.timeline.urgentSoon', {
                        name: urgent.name,
                        count: urgent.days,
                      })
                }
              />
              {urgent.health === 'expired'
                ? t('certHub.timeline.urgentExpired', { name: urgent.name })
                : t('certHub.timeline.urgentSoon', {
                    name: urgent.name,
                    count: urgent.days,
                  })}
            </button>
            {fix ? fix(urgent) : null}
          </div>
        ) : null}
      </div>
      <ol className="grid grid-cols-14 gap-px overflow-hidden rounded-md bg-border">
        {columns.map((col, i) => (
          <li
            key={labelOf(i)}
            aria-label={`${labelOf(i)}: ${String(col.length)}`}
            className={cn(
              'flex min-w-0 flex-col items-center gap-1 bg-card px-0.5 pt-1.5 pb-1',
              i === 0 && col.length > 0 && 'bg-tone-danger-soft',
            )}
          >
            <span className="flex h-11 flex-col-reverse items-center justify-start gap-1">
              {col.slice(0, MAX_DOTS).map((item) => (
                <button
                  key={item.id}
                  type="button"
                  title={item.name}
                  aria-label={t('certHub.timeline.marker', {
                    name: item.name,
                    when: labelOf(i),
                  })}
                  onClick={() => {
                    onOpen(item.id)
                  }}
                  className={cn(
                    'size-2.5 rounded-full outline-none ring-offset-1 ring-offset-card hover:ring-2 hover:ring-border focus-visible:ring-2 focus-visible:ring-ring',
                    TONE_DOT[HEALTH_TONE[item.health]],
                  )}
                />
              ))}
              {col.length > MAX_DOTS ? (
                <span className="text-xs leading-none tabular-nums text-muted-foreground">
                  +{col.length - MAX_DOTS}
                </span>
              ) : null}
            </span>
            <span
              className={cn(
                'w-full truncate text-center text-xs leading-none',
                i === 0 ? 'text-tone-danger' : 'text-muted-foreground',
              )}
            >
              <span className="sm:hidden">{shortLabelOf(i)}</span>
              <span className="hidden sm:inline">{labelOf(i)}</span>
            </span>
          </li>
        ))}
      </ol>
    </section>
  )
}

// ref: 93ba010ab5c3
