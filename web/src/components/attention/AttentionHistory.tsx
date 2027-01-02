import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExportCsvButton } from '@/components/export/ExportCsvButton'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatAbsolute } from '@/lib/dateFormat'
import {
  ATTENTION_HISTORY_MAX,
  ATTENTION_HISTORY_PAGE,
  attentionHistoryQueryOptions,
} from '@/queries/attentionDelivery'

const MINUTE = 60
const HOUR = 60 * MINUTE

function lasted(seconds: number): string {
  if (seconds < HOUR) return `${Math.max(1, Math.round(seconds / MINUTE))}m`
  const h = Math.floor(seconds / HOUR)
  return `${h}h ${Math.round((seconds - h * HOUR) / MINUTE)}m`
}

/** Warnings that opened and cleared. Reads nothing until opened. */
export function AttentionHistory() {
  const { t } = useTranslation('attention')
  const [open, setOpen] = useState(
    () => new URLSearchParams(window.location.search).get('tab') === 'history',
  )
  const [limit, setLimit] = useState(ATTENTION_HISTORY_PAGE)
  const { data, error, isFetching } = useQuery({
    ...attentionHistoryQueryOptions(limit),
    enabled: open,
  })
  return (
    <section className="space-y-2">
      <Button
        size="sm"
        variant="ghost"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {t('history.title')}
      </Button>
      {open && error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      {open && data?.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('history.empty')}</p>
      ) : null}
      {open && data?.length ? (
        <ExportCsvButton
          filename="warning-history.csv"
          rows={() => [
            [
              t('history.csv.title'),
              t('history.csv.opened'),
              t('history.csv.cleared'),
              t('history.csv.silencedBy'),
            ],
            ...data.map((e) => [
              e.title,
              e.opened_at,
              e.cleared_at ?? '',
              e.silenced ? e.silenced_by || '-' : '',
            ]),
          ]}
        />
      ) : null}
      {open && data?.length ? (
        <ul className="space-y-2">
          {data.map((e) => (
            <li
              key={e.id}
              className="rounded-lg border border-border bg-card p-3 text-sm"
            >
              <p className="flex flex-wrap items-center gap-2 font-medium">
                <a className="min-w-0 break-words underline" href={e.link}>
                  {e.title}
                </a>
                <Badge variant={e.cleared_at ? 'muted' : 'destructive'}>
                  {e.cleared_at ? t('history.cleared') : t('history.open')}
                </Badge>
              </p>
              <p className="text-xs text-muted-foreground">
                {formatAbsolute(new Date(e.opened_at))} ·{' '}
                {t('history.lasted', { time: lasted(e.duration_seconds) })}
                {e.silenced
                  ? ` · ${t('history.silencedBy', { who: e.silenced_by || '-' })}`
                  : ''}
              </p>
              {e.send_error ? (
                <p className="text-xs text-tone-warning">
                  {t('history.sendFailed', { error: e.send_error })}
                </p>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {open && (data?.length ?? 0) >= limit && limit < ATTENTION_HISTORY_MAX ? (
        <Button
          size="sm"
          variant="outline"
          disabled={isFetching}
          onClick={() =>
            setLimit((n) =>
              Math.min(n + ATTENTION_HISTORY_PAGE, ATTENTION_HISTORY_MAX),
            )
          }
        >
          {t('history.loadMore')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: c1fbd8eb5289
