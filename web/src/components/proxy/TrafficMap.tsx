// Isometric picture of the traffic path: internet, the proxy holding ports 80
// and 443, then every destination. Animation stops with reduced motion.
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import type { MapTarget, RouteHealth } from './proxyModel'

const ProxyActionDialogs = lazy(() => import('./ProxyActionDialogs'))

const MAX_NODES = 4
// Every connector leaves and enters a box at the middle of its side face.
const MID = 136

const HEALTH_STROKE: Record<RouteHealth, string> = {
  ok: 'stroke-emerald-500',
  problem: 'stroke-red-500',
  unknown: 'stroke-muted-foreground/60',
}
const HEALTH_FILL: Record<RouteHealth, string> = {
  ok: 'fill-emerald-500/15',
  problem: 'fill-red-500/15',
  unknown: 'fill-muted',
}

function Block({
  x,
  y,
  w,
  depth,
  top,
  stroke,
}: {
  x: number
  y: number
  w: number
  depth: number
  top: string
  stroke: string
}) {
  const h = w / 2
  const left = `${x - w},${y} ${x},${y + h} ${x},${y + h + depth} ${x - w},${y + depth}`
  const right = `${x + w},${y} ${x},${y + h} ${x},${y + h + depth} ${x + w},${y + depth}`
  const cap = `${x},${y - h} ${x + w},${y} ${x},${y + h} ${x - w},${y}`
  return (
    <g className={cn('stroke-1', stroke)} strokeLinejoin="round">
      <ellipse
        cx={x}
        cy={y + h + depth + 6}
        rx={w}
        ry={h / 3}
        className="fill-foreground/5 stroke-none"
      />
      <polygon points={left} className="fill-muted" />
      <polygon points={right} className="fill-muted-foreground/20" />
      <polygon points={cap} className="fill-card" />
      <polygon points={cap} className={top} />
    </g>
  )
}

function Wire({
  d,
  tone,
  active,
  dim,
}: {
  d: string
  tone: RouteHealth
  active: boolean
  dim: boolean
}) {
  return (
    <g className={dim ? 'opacity-25' : undefined}>
      <path
        d={d}
        fill="none"
        strokeDasharray={tone === 'unknown' ? '4 5' : undefined}
        className={cn(
          active
            ? 'stroke-primary stroke-3'
            : cn('stroke-2', HEALTH_STROKE[tone]),
        )}
      />
      {tone !== 'problem' || active ? (
        <circle
          r={active ? 5 : 3}
          className={cn(
            'motion-reduce:hidden',
            active ? 'fill-primary' : 'fill-emerald-500',
          )}
        >
          <animateMotion
            path={d}
            dur={active ? '1.4s' : '3s'}
            repeatCount="indefinite"
          />
        </circle>
      ) : null}
    </g>
  )
}

export function TrafficMap({
  targets,
  proxy,
  proxyName,
  activeId,
  tracing,
}: {
  targets: MapTarget[]
  /** Null when the proxy has no brand mark (HAProxy). */
  proxy: BrandIconName | null
  proxyName: string
  activeId: string
  tracing: boolean
}) {
  const { t } = useTranslation('proxyPage')
  const active = targets.find((x) => x.id === activeId)
  const ordered = active
    ? [active, ...targets.filter((x) => x.id !== activeId)]
    : targets
  const shown = ordered.slice(0, MAX_NODES)
  const hidden = ordered.length - shown.length
  const empty = shown.length === 0
  const gap = shown.length > 1 ? Math.min(110, 204 / (shown.length - 1)) : 0
  const ys = shown.map((_, i) => MID + (i - (shown.length - 1) / 2) * gap)
  const [adding, setAdding] = useState<'map.app' | 'map.external' | null>(
    null,
  )
  const bad = targets.filter((x) => x.health === 'problem').length
  const proxyHealth: RouteHealth = targets.length === 0 ? 'unknown' : 'ok'

  return (
    <figure className="min-w-0">
      <div className="flex h-full min-h-0 items-stretch">
        <svg
          viewBox={empty ? '0 0 358 272' : '0 0 720 272'}
          preserveAspectRatio={empty ? 'xMaxYMid meet' : 'xMidYMid meet'}
          role="img"
          aria-label={t('map.label', {
            proxy: proxyName,
            count: targets.length,
            problems: bad,
          })}
          className={cn(
            'h-full min-h-0 min-w-0',
            empty ? 'flex-[3_1_0]' : 'w-full',
          )}
        >
          <Wire
            d={`M114 ${MID} L222 ${MID}`}
            tone={proxyHealth}
            active={tracing}
            dim={false}
          />
          {shown.map((target, i) => {
            const y = ys[i] ?? MID
            return (
              <Wire
                key={target.id}
                d={`M358 ${MID} C404 ${MID} 404 ${y} 450 ${y}`}
                tone={target.health}
                active={tracing && target.id === activeId}
                dim={tracing && activeId !== '' && target.id !== activeId}
              />
            )
          })}
          <Block
            x={70}
            y={128}
            w={44}
            depth={16}
            top="fill-sky-500/20"
            stroke="stroke-sky-500/60"
          />
          <text
            x={70}
            y={192}
            textAnchor="middle"
            className="fill-muted-foreground text-xs max-sm:text-xl"
          >
            {t('map.internet')}
          </text>
          <Block
            x={290}
            y={116}
            w={68}
            depth={40}
            top="fill-primary/15"
            stroke="stroke-primary/60"
          />
          {proxy ? (
            <foreignObject x={272} y={98} width={36} height={36}>
              <BrandIcon name={proxy} className="size-9" aria-hidden="true" />
            </foreignObject>
          ) : (
            <text
              x={290}
              y={122}
              textAnchor="middle"
              className="fill-foreground text-base font-bold max-sm:text-xl"
            >
              HA
            </text>
          )}
          <text
            x={290}
            y={214}
            textAnchor="middle"
            className="fill-foreground text-sm font-medium max-sm:text-xl"
          >
            {proxyName}
          </text>
          <text
            x={290}
            y={232}
            textAnchor="middle"
            className="fill-muted-foreground text-xs max-sm:text-xl"
          >
            {t('map.ports')}
          </text>
          {shown.map((target, i) => {
            const y = ys[i] ?? MID
            return (
              <g
                key={target.id}
                className={
                  tracing && activeId !== '' && target.id !== activeId
                    ? 'opacity-40'
                    : undefined
                }
              >
                <Block
                  x={480}
                  y={y - 6}
                  w={30}
                  depth={12}
                  top={HEALTH_FILL[target.health]}
                  stroke={
                    target.id === activeId && tracing
                      ? 'stroke-primary'
                      : HEALTH_STROKE[target.health]
                  }
                />
                <text
                  x={520}
                  y={y}
                  className="fill-foreground text-sm max-sm:text-xl"
                >
                  {target.label.length > 20
                    ? `${target.label.slice(0, 19)}…`
                    : target.label}
                </text>
                <text
                  x={520}
                  y={y + 16}
                  className="fill-muted-foreground text-xs max-sm:text-xl"
                >
                  {target.health === 'problem'
                    ? t('map.problem')
                    : target.external
                      ? t('map.external')
                      : t('map.domains', { count: target.domains })}
                </text>
              </g>
            )
          })}
        </svg>
        {empty ? (
          <>
            <svg
              viewBox="0 0 100 100"
              preserveAspectRatio="none"
              aria-hidden="true"
              className="h-full min-w-6 flex-1"
            >
              {[25, 75].map((y) => (
                <path
                  key={y}
                  d={`M0 50 C50 50 50 ${y} 100 ${y}`}
                  fill="none"
                  strokeDasharray="4 5"
                  vectorEffect="non-scaling-stroke"
                  className="stroke-muted-foreground/60 stroke-2"
                />
              ))}
            </svg>
            <ul className="grid w-32 shrink-0 grid-rows-2 sm:w-44">
              {(['map.app', 'map.external'] as const).map((slot) => (
                <li key={slot} className="flex items-center py-2">
                  <button
                    type="button"
                    onClick={() => setAdding(slot)}
                    className="flex h-16 w-full flex-col items-start justify-center rounded-xl border-2 border-dashed border-muted-foreground/40 px-3 text-left hover:border-primary hover:bg-primary/5 focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    <span className="text-sm font-medium">{t(slot)}</span>
                    <span className="text-xs text-primary">
                      + {t('actions.route.title')}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>
      {hidden > 0 ? (
        <figcaption className="text-right text-xs text-muted-foreground">
          {t('map.more', { count: hidden })}
        </figcaption>
      ) : null}
      {adding ? (
        <Suspense fallback={null}>
          <ProxyActionDialogs
            dialog="route"
            rows={[]}
            initialMode={adding === 'map.external' ? 'url' : 'port'}
            onClose={() => setAdding(null)}
          />
        </Suspense>
      ) : null}
    </figure>
  )
}

// ref: 7b7d1ab86303
