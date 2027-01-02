import { useState, type MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { formatDate } from '@/lib/format'
import type { BaseBackupHistoryRecord, PITRStatus } from '../../types/pitr'

const ms = (iso: string | undefined) => (iso ? new Date(iso).getTime() : NaN)

/** What can be restored by time, where the gaps are, and a way to pick a moment. */
export function RecoveryTimeline({
  status,
  backups,
  onPick,
}: Readonly<{
  status: PITRStatus
  backups: BaseBackupHistoryRecord[]
  onPick?: (iso: string) => void
}>) {
  const { t } = useTranslation('databases')
  const [chosen, setChosen] = useState<number | null>(null)
  const [mountedAt] = useState(() => Date.now())
  const from = ms(status.window_start)
  const to = ms(status.window_end)
  if (!status.has_base_backup || !(to > from)) return null

  const start = Math.min(ms(status.enabled_at) || from, from)
  const end = Math.max(mountedAt, to)
  const at = (time: number) => ((time - start) / (end - start)) * 100
  const percent = (value: number) => `${String(value)}%`
  // The window moves while the page is open, so keep the choice inside it.
  const value = Math.min(Math.max(chosen ?? to, from), to)

  const pickFromBar = (event: MouseEvent<SVGSVGElement>) => {
    const box = event.currentTarget.getBoundingClientRect()
    if (!box.width) return
    const time =
      start + ((event.clientX - box.left) / box.width) * (end - start)
    if (time >= from && time <= to) setChosen(time)
  }

  const gaps = [
    { x: 0, width: at(from) },
    { x: at(to), width: 100 - at(to) },
  ].filter((gap) => gap.width > 0.5)

  return (
    <section
      aria-label={t('pitrTimeline.title')}
      className="flex flex-col gap-2 rounded-xl border border-border p-3"
    >
      <h3 className="text-sm font-semibold text-foreground">
        {t('pitrTimeline.title')}
      </h3>
      <svg
        className="h-8 w-full cursor-pointer overflow-visible"
        onClick={onPick ? pickFromBar : undefined}
        aria-hidden="true"
      >
        {gaps.map((gap) => (
          <rect
            key={gap.x}
            x={percent(gap.x)}
            width={percent(gap.width)}
            y="8"
            height="16"
            rx="4"
            className="fill-muted stroke-border [stroke-dasharray:4_3]"
          />
        ))}
        <rect
          x={percent(at(from))}
          width={percent(at(to) - at(from))}
          y="8"
          height="16"
          rx="4"
          className="fill-tone-success/40"
        />
        {backups
          .filter((b) => b.status !== 'running' && ms(b.started_at) >= start)
          .map((b) => (
            <rect
              key={b.id}
              x={percent(at(ms(b.started_at)))}
              width="3"
              y="4"
              height="24"
              rx="1.5"
              className={
                b.status === 'succeeded'
                  ? 'fill-foreground'
                  : 'fill-destructive'
              }
            >
              <title>{formatDate(b.started_at, b.id)}</title>
            </rect>
          ))}
        {onPick ? (
          <circle
            cx={percent(at(value))}
            cy="16"
            r="6"
            className="fill-primary stroke-background stroke-2"
          />
        ) : null}
      </svg>
      <div className="flex justify-between gap-2 text-xs text-muted-foreground tabular-nums">
        <span>{formatDate(new Date(start).toISOString(), '-')}</span>
        <span>{formatDate(new Date(end).toISOString(), '-')}</span>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('pitrTimeline.legend')}
      </p>
      {onPick ? (
        <div className="flex flex-wrap items-center gap-3">
          <input
            type="range"
            className="min-w-48 flex-1 accent-primary"
            aria-label={t('pitrTimeline.pick')}
            aria-valuetext={formatDate(new Date(value).toISOString(), '-')}
            min={from}
            max={to}
            step={1000}
            value={value}
            onChange={(event) => setChosen(Number(event.target.value))}
          />
          <span className="text-sm tabular-nums">
            {formatDate(new Date(value).toISOString(), '-')}
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onPick(new Date(value).toISOString())}
          >
            {t('pitrTimeline.restore')}
          </Button>
        </div>
      ) : null}
    </section>
  )
}

// ref: b194edf38441
