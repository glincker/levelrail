import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import {
  useFleetHealth,
  type FleetHealth,
  type FleetHealthApp,
  type FleetHealthMarker,
  type FleetHealthStatus,
  type FleetHealthWindow,
} from '@/queries/fleetHealth'
import { FLOATING_CARD } from '../dashboard/cardStyle'

const FILL: Record<FleetHealthStatus, string> = {
  up: 'bg-tone-success-solid',
  degraded: 'bg-tone-warning-solid',
  down: 'bg-tone-danger-solid',
  stopped: 'bg-tone-info-solid',
  unknown: 'bg-tone-neutral-soft',
}

const STATUSES = Object.keys(FILL) as FleetHealthStatus[]

const FOCUS =
  'focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none'

interface Segment {
  status: FleetHealthStatus
  start: number
  length: number
}

function toSegments(buckets: FleetHealthStatus[]): Segment[] {
  const out: Segment[] = []
  buckets.forEach((status, i) => {
    const last = out.at(-1)
    if (last?.status === status) last.length += 1
    else out.push({ status, start: i, length: 1 })
  })
  return out
}

// One marker per bucket: an alert outranks a failed deploy, which outranks a deploy.
const MARKER_RANK = { alert: 2, deploy_failed: 1, deploy: 0 }

function markersByBucket(app: FleetHealthApp, data: FleetHealth) {
  const out = new Map<number, FleetHealthMarker>()
  const since = Date.parse(data.since)
  for (const m of app.markers) {
    const i = Math.min(
      app.buckets.length - 1,
      Math.floor((Date.parse(m.at) - since) / (data.bucket_seconds * 1000)),
    )
    const seen = out.get(i)
    if (!seen || MARKER_RANK[m.kind] >= MARKER_RANK[seen.kind]) out.set(i, m)
  }
  return out
}

function when(ms: number): string {
  return formatDateTime(new Date(ms), {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
}

function Marker({ app, marker }: { app: string; marker: FleetHealthMarker }) {
  const { t } = useTranslation('dashboard')
  const label = t(`swimlane.marker.${marker.kind}`, {
    name: app,
    at: when(Date.parse(marker.at)),
    label: marker.label ?? '',
  })
  const className = cn('flex size-3.5 justify-center rounded-sm', FOCUS)
  if (marker.kind === 'alert') {
    return (
      <Link
        to="/apps/$name/alerts"
        params={{ name: app }}
        aria-label={label}
        title={label}
        className={cn(className, 'text-tone-warning')}
      >
        <BellGlassIcon aria-hidden="true" className="size-3.5 shrink-0" />
      </Link>
    )
  }
  return (
    <Link
      to="/apps/$name/deploys/$deployId/logs"
      params={{ name: app, deployId: marker.id }}
      aria-label={label}
      title={label}
      className={cn(
        className,
        marker.kind === 'deploy_failed'
          ? 'text-tone-danger'
          : 'text-muted-foreground',
      )}
    >
      <RocketGlassIcon aria-hidden="true" className="size-3.5 shrink-0" />
    </Link>
  )
}

function Row({ app, data }: { app: FleetHealthApp; data: FleetHealth }) {
  const { t } = useTranslation('dashboard')
  const markers = markersByBucket(app, data)
  const since = Date.parse(data.since)
  const step = data.bucket_seconds * 1000
  return (
    <li className="grid items-end gap-x-3 gap-y-1 sm:grid-cols-[10rem_1fr]">
      <TruncatedText as="span" text={app.name} className="truncate text-sm" />
      <div className="min-w-0 px-0.5">
        <div className="flex h-4">
          {app.buckets.map((_, i) => {
            const marker = markers.get(i)
            return (
              <div key={i} className="flex min-w-0 flex-1 justify-center">
                {marker ? <Marker app={app.name} marker={marker} /> : null}
              </div>
            )
          })}
        </div>
        <div className="flex h-3 overflow-hidden rounded-full">
          {toSegments(app.buckets).map((s) => {
            const label = t('swimlane.segment', {
              name: app.name,
              status: t(`swimlane.status.${s.status}`),
              from: when(since + s.start * step),
              to: when(since + (s.start + s.length) * step),
            })
            return (
              <Link
                key={s.start}
                to={
                  s.status === 'down' || s.status === 'degraded'
                    ? '/apps/$name/alerts'
                    : '/apps/$name/health'
                }
                params={{ name: app.name }}
                aria-label={label}
                title={label}
                className={cn(
                  'flex min-w-0 focus-visible:ring-2 focus-visible:ring-foreground focus-visible:outline-none focus-visible:ring-inset',
                  FILL[s.status],
                )}
              >
                {/* Fixed units overflow the bar, so flex shrink sizes each segment by length. */}
                {Array.from({ length: s.length }, (_, i) => (
                  <span key={i} className="w-20 min-w-0" />
                ))}
              </Link>
            )
          })}
        </div>
      </div>
    </li>
  )
}

/** FleetHealthSwimlane shows each readable app's status over time; absent with no apps. */
export default function FleetHealthSwimlane() {
  const { t } = useTranslation('dashboard')
  const [window, setWindow] = useState<FleetHealthWindow>('24h')
  const { data } = useFleetHealth(window)
  if (!data?.apps?.length) return null
  return (
    <section
      aria-label={t('swimlane.title')}
      className={cn(FLOATING_CARD, 'space-y-3 rounded-xl px-4 py-3 sm:px-5')}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-sm font-semibold">{t('swimlane.title')}</h2>
        <SegmentedControl
          aria-label={t('swimlane.windowLabel')}
          value={window}
          onValueChange={setWindow}
          options={[
            { value: '24h', label: t('swimlane.window.day') },
            { value: '7d', label: t('swimlane.window.week') },
          ]}
        />
      </div>
      <ul className="max-h-96 space-y-2 overflow-y-auto">
        {data.apps.map((app) => (
          <Row key={app.name} app={app} data={data} />
        ))}
      </ul>
      {data.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('swimlane.truncated', { count: data.apps.length })}
        </p>
      ) : null}
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {STATUSES.map((status) => (
          <li key={status} className="flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className={cn('size-2.5 rounded-full', FILL[status])}
            />
            {t(`swimlane.status.${status}`)}
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('swimlane.note')}</p>
    </section>
  )
}

// ref: 972b9609869c
