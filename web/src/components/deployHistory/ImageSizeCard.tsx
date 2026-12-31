import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { formatBytes } from '../../lib/format'
import { useImageHistory } from '../../queries/imageHistory'

const BAR_W = 6
const BAR_GAP = 2
const CHART_H = 20

/** One line of image size history, with a warning when the newest image grew sharply. */
export function ImageSizeCard({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('imageHistory')
  const { data, error } = useImageHistory(appName)
  if (error) {
    return (
      <p role="alert" className="text-xs text-muted-foreground">
        {t('loadError')}
      </p>
    )
  }
  const points = data?.points ?? []
  const latest = points[points.length - 1]
  if (!data || !latest) return null

  const max = Math.max(...points.map((p) => p.bytes))
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <svg
        role="img"
        aria-label={t('chartLabel', { count: points.length })}
        viewBox={`0 0 ${points.length * (BAR_W + BAR_GAP)} ${CHART_H}`}
        className="h-5 w-20 shrink-0"
        preserveAspectRatio="none"
      >
        {points.map((p, i) => {
          const h = Math.max(2, (p.bytes / max) * CHART_H)
          return (
            <rect
              key={p.deploy_id}
              x={i * (BAR_W + BAR_GAP)}
              y={CHART_H - h}
              width={BAR_W}
              height={h}
              rx={1}
              className={p.grew ? 'fill-destructive' : 'fill-primary'}
            />
          )
        })}
      </svg>
      <span className="text-xs">
        <span className="text-muted-foreground">{t('label')}</span>{' '}
        <span className="font-semibold tabular-nums">
          {formatBytes(latest.bytes)}
        </span>
      </span>
      {latest.grew ? (
        <span role="status" className="text-xs text-destructive">
          {t('grew', {
            delta: formatBytes(latest.delta_bytes),
            percent: data.warn_percent,
          })}
        </span>
      ) : null}
    </div>
  )
}
