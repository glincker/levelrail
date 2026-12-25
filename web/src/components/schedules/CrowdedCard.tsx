import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { useSchedulePressure } from '@/queries/scheduleSpread'

const SpreadDialog = lazy(() => import('./SpreadDialog'))

function shade(count: number, peak: number): string {
  if (count === 0) return 'bg-muted'
  const share = count / peak
  if (share > 0.66) return 'bg-primary'
  return share > 0.33 ? 'bg-primary/60' : 'bg-primary/30'
}

export default function CrowdedCard() {
  const { t } = useTranslation('scheduleSpread')
  const { data } = useSchedulePressure()
  const [open, setOpen] = useState(false)
  if (!data || data.spots.length === 0) return null
  const peak = Math.max(1, ...data.hours)

  return (
    <section
      aria-label={t('title')}
      className="space-y-3 rounded-lg border bg-card p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <Button size="sm" onClick={() => setOpen(true)}>
          {t('spread')}
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">
        {t('explain', { count: data.spots[0]?.count ?? 0 })}
      </p>
      <ol className="flex gap-0.5" aria-label={t('strip')}>
        {data.hours.map((count, hour) => (
          <li
            key={hour}
            className={cn('h-6 flex-1 rounded-sm', shade(count, peak))}
            title={t('hour', { hour, count })}
          >
            <span className="sr-only">{t('hour', { hour, count })}</span>
          </li>
        ))}
      </ol>
      <ul className="space-y-1 text-sm">
        {data.spots.map((s) => (
          <li key={`${s.server ?? ''}-${s.time}`} className="flex gap-2">
            <span className="shrink-0 tabular-nums">
              {t('spot', {
                time: s.time,
                count: s.count,
                server: s.server || t('thisServer'),
              })}
            </span>
            <TruncatedText
              text={s.ids.join(', ')}
              className="min-w-0 flex-1 text-muted-foreground"
            />
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">
        {t('basis', { zone: data.timezone })}
        {data.hidden > 0 ? ` ${t('hidden', { count: data.hidden })}` : ''}
      </p>
      {open ? (
        <Suspense fallback={null}>
          <SpreadDialog onClose={() => setOpen(false)} />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: d45e2c2e0cb5
