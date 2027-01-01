// The 3D stage: one canvas with HTML labels pinned to the machines in it. The
// labels are real buttons, so the picture also works by keyboard and reader.
import {
  lazy,
  Suspense,
  useEffect,
  useEffectEvent,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { PauseGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { useReducedMotion } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { MapTarget, RouteHealth } from '../proxyModel'
import { createEngine, type Engine } from './engine'
import { buildLayout } from './layout'
import { ClipReveal } from '@/components/ui/ClipReveal'

const ProxyActionDialogs = lazy(() => import('../ProxyActionDialogs'))

// Same order as the stand-ins in the layout.
const SLOTS = ['map.app', 'map.external'] as const
const NARROW = 520
const BADGE = 256

const DOT: Record<RouteHealth, string> = {
  ok: 'bg-emerald-500',
  problem: 'bg-red-500',
  unknown: 'bg-muted-foreground/60',
}

/** Draws the proxy's mark on the plate that sits on the appliance lid. */
function drawBadge(engine: Engine, mark: SVGSVGElement | null) {
  const plate = document.createElement('canvas')
  plate.width = BADGE
  plate.height = BADGE
  const pen = plate.getContext('2d')
  if (!pen) return
  pen.fillStyle = '#f1f4f8'
  pen.fillRect(0, 0, BADGE, BADGE)
  if (!mark) {
    pen.fillStyle = '#16191f'
    pen.font = `700 ${BADGE * 0.44}px system-ui, sans-serif`
    pen.textAlign = 'center'
    pen.textBaseline = 'middle'
    pen.fillText('HA', BADGE / 2, BADGE * 0.53)
    engine.setBadge(plate)
    return
  }
  const copy = mark.cloneNode(true) as SVGSVGElement
  copy.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
  copy.setAttribute('width', String(BADGE))
  copy.setAttribute('height', String(BADGE))
  copy.setAttribute('color', '#16191f')
  const image = new Image()
  image.onload = () => {
    const inset = BADGE * 0.17
    pen.drawImage(image, inset, inset, BADGE - 2 * inset, BADGE - 2 * inset)
    engine.setBadge(plate)
  }
  const xml = new XMLSerializer().serializeToString(copy)
  image.src = `data:image/svg+xml,${encodeURIComponent(xml)}`
}

export interface ProxyStageProps {
  targets: MapTarget[]
  /** Null when the proxy has no brand mark (HAProxy). */
  proxy: BrandIconName | null
  proxyName: string
  activeId: string
  tracing: boolean
}

export default function ProxyStage({
  targets,
  proxy,
  proxyName,
  activeId,
  tracing,
  onFail,
}: ProxyStageProps & { onFail: () => void }) {
  const { t } = useTranslation('proxyPage')
  const { t: tMotion } = useTranslation('statePlaceholders')
  const reduced = useReducedMotion()
  const [paused, setPaused] = useState(false)
  const [visible, setVisible] = useState(false)
  const [narrow, setNarrow] = useState(false)
  const [hover, setHover] = useState('')
  const [pinned, setPinned] = useState('')
  const [engine, setEngine] = useState<Engine | null>(null)
  const host = useRef<HTMLDivElement>(null)
  const mark = useRef<HTMLSpanElement>(null)
  const internet = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const slots = useRef<(HTMLLIElement | null)[]>([])
  const [adding, setAdding] = useState<'map.app' | 'map.external' | null>(null)
  const nodes = useRef(new Map<string, HTMLLIElement>())

  const layout = buildLayout(targets, activeId, narrow)
  const shown = layout.nodes
  const moving = !paused && !reduced
  const motionLabel = reduced
    ? tMotion('lb.topology.motionOff')
    : tMotion(moving ? 'lb.topology.pause' : 'lb.topology.play')
  const bad = targets.filter((x) => x.health === 'problem').length

  const place = useEffectEvent(
    (
      at: (p: readonly [number, number, number]) => readonly [number, number],
    ) => {
      const pin = (
        el: HTMLElement | null | undefined,
        p: readonly [number, number, number] | undefined,
      ) => {
        if (!el || !p) return
        const [x, y] = at(p)
        el.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0)`
      }
      pin(internet.current, layout.labels.internet)
      pin(box.current, layout.labels.proxy)
      slots.current.forEach((el, i) => pin(el, layout.labels.nodes[i]))
      shown.forEach((node, i) => {
        const p = layout.labels.nodes[i]
        if (p && node.target) pin(nodes.current.get(node.target.id), p)
      })
    },
  )
  const fail = useEffectEvent(onFail)

  useEffect(() => {
    const el = host.current
    if (!el) return
    // A fresh canvas each time: a released context cannot be reused.
    const canvas = document.createElement('canvas')
    canvas.className = 'absolute inset-0 size-full'
    canvas.setAttribute('aria-hidden', 'true')
    el.prepend(canvas)
    let made: Engine
    try {
      made = createEngine(canvas, {
        onPlace: (at) => place(at),
        onFail: () => fail(),
        onTired: () => setPaused(true),
      })
    } catch {
      canvas.remove()
      fail()
      return
    }
    const root = document.documentElement
    const theme = () => made.setDark(root.classList.contains('dark'))
    theme()
    const themes = new MutationObserver(theme)
    themes.observe(root, { attributes: true, attributeFilter: ['class'] })
    const sizes = new ResizeObserver(([entry]) => {
      const { width, height } = entry?.contentRect ?? { width: 0, height: 0 }
      const small = width < NARROW
      setNarrow(small)
      made.resize(width, height, {
        top: small ? 24 : 38,
        right: small ? 16 : 24,
        bottom: 44,
        left: small ? 20 : 16,
      })
    })
    sizes.observe(el)
    let near = false
    const see = () => setVisible(near && !document.hidden)
    const views = new IntersectionObserver(([entry]) => {
      near = entry?.isIntersecting ?? false
      see()
    })
    views.observe(el)
    document.addEventListener('visibilitychange', see)
    // After this pass, so mounting does not render twice in a row.
    let alive = true
    queueMicrotask(() => alive && setEngine(made))
    return () => {
      alive = false
      themes.disconnect()
      sizes.disconnect()
      views.disconnect()
      document.removeEventListener('visibilitychange', see)
      made.dispose()
      canvas.remove()
      setEngine(null)
    }
  }, [])

  const at = (id: string) => shown.findIndex((n) => n.target?.id === id)
  useEffect(() => {
    if (!engine) return
    engine.setLayout(layout)
    engine.setState({
      health: shown.map((n) => n.target?.health ?? 'unknown'),
      proxyHealth: targets.length === 0 ? 'unknown' : 'ok',
      active: at(activeId),
      tracing,
      waiting: targets.length === 0,
      hover: at(hover || pinned),
    })
  })

  useEffect(() => {
    engine?.run(moving && visible)
  }, [engine, moving, visible])

  useEffect(() => {
    const el = mark.current
    if (!engine) return
    if (!proxy || !el) {
      drawBadge(engine, null)
      return
    }
    // The mark arrives in its own chunk, so wait for it to land in the page.
    const use = () => {
      const svg = el.querySelector('svg')
      if (svg) drawBadge(engine, svg)
      return svg !== null
    }
    if (use()) return
    const wait = new MutationObserver(() => {
      if (use()) wait.disconnect()
    })
    wait.observe(el, { childList: true, subtree: true })
    return () => wait.disconnect()
  }, [engine, proxy])

  return (
    <figure
      aria-label={t('map.label', {
        proxy: proxyName,
        count: targets.length,
        problems: bad,
      })}
      className="relative h-full min-h-56 min-w-0"
    >
      <div
        ref={host}
        className="relative size-full min-h-56 overflow-hidden"
        onPointerMove={(e) => {
          if (reduced || e.pointerType === 'touch') return
          const r = e.currentTarget.getBoundingClientRect()
          engine?.lookAt(
            ((e.clientX - r.left) / r.width) * 2 - 1,
            ((e.clientY - r.top) / r.height) * 2 - 1,
          )
        }}
        onPointerLeave={() => engine?.lookAt(0, 0)}
      >
        <span ref={mark} className="hidden" aria-hidden="true">
          {proxy ? <BrandIcon name={proxy} /> : null}
        </span>
        <div ref={internet} className="absolute top-0 left-0">
          <p className="-translate-x-1/2 pt-1 text-xs whitespace-nowrap text-muted-foreground">
            {t('map.internet')}
          </p>
        </div>
        <div ref={box} className="absolute top-0 left-0">
          <div className="-translate-x-1/2 pt-1 text-center whitespace-nowrap">
            <p className="text-sm font-medium">{proxyName}</p>
            <p className="text-xs text-muted-foreground">{t('map.ports')}</p>
          </div>
        </div>
        <ul>
          {shown.map(({ target, back }) => {
            if (!target) return null
            const faded = tracing && activeId !== '' && target.id !== activeId
            return (
              <li
                key={target.id}
                ref={(el) => {
                  if (el) nodes.current.set(target.id, el)
                  else nodes.current.delete(target.id)
                }}
                className="absolute top-0 left-0"
              >
                <button
                  type="button"
                  aria-pressed={pinned === target.id}
                  title={target.label}
                  onClick={() =>
                    setPinned(pinned === target.id ? '' : target.id)
                  }
                  onPointerEnter={() => setHover(target.id)}
                  onPointerLeave={() => setHover('')}
                  onFocus={() => setHover(target.id)}
                  onBlur={() => setHover('')}
                  className={cn(
                    'block max-w-20 -translate-x-1/2 rounded-md px-1.5 py-0.5 text-center transition-opacity outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring sm:max-w-32',
                    back && '-translate-y-full',
                    pinned === target.id && 'bg-muted/60',
                    faded && 'opacity-40',
                  )}
                >
                  <span className="flex items-center justify-center gap-1.5 text-xs font-medium sm:text-sm">
                    <span
                      aria-hidden="true"
                      className={cn(
                        'size-1.5 shrink-0 rounded-full',
                        DOT[target.health],
                      )}
                    />
                    <span className="truncate">
                      <ClipReveal text={target.label} />
                      {target.label}
                    </span>
                  </span>
                  <span
                    className={cn(
                      'block truncate text-xs text-muted-foreground',
                      narrow && 'sr-only',
                    )}
                  >
                    <ClipReveal
                      text={
                        target.health === 'problem'
                          ? t('map.problem')
                          : target.external
                            ? t('map.external')
                            : t('map.domains', { count: target.domains })
                      }
                    />
                    {target.health === 'problem'
                      ? t('map.problem')
                      : target.external
                        ? t('map.external')
                        : t('map.domains', { count: target.domains })}
                  </span>
                </button>
              </li>
            )
          })}
        </ul>
        {targets.length === 0 ? (
          <ul aria-label={t('map.empty')}>
            {SLOTS.map((slot, i) => (
              <li
                key={slot}
                ref={(el) => {
                  slots.current[i] = el
                }}
                className="absolute top-0 left-0"
              >
                <button
                  type="button"
                  onClick={() => setAdding(slot)}
                  className={cn(
                    'block -translate-x-1/2 rounded-md px-1.5 py-0.5 text-center whitespace-nowrap outline-none hover:bg-primary/10 focus-visible:ring-2 focus-visible:ring-ring',
                    layout.nodes[i]?.back && '-translate-y-full',
                  )}
                >
                  <span className="block text-xs font-medium sm:text-sm">
                    {t(slot)}
                  </span>
                  <span className="block text-xs text-primary">
                    + {t('actions.route.title')}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        ) : null}
        <div className="absolute top-0 right-0 flex items-center gap-1">
          {layout.hidden > 0 ? (
            <figcaption className="text-xs text-muted-foreground">
              {t('map.more', { count: layout.hidden })}
            </figcaption>
          ) : null}
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={motionLabel}
            title={motionLabel}
            disabled={reduced}
            onClick={() => setPaused(!paused)}
          >
            {moving ? (
              <PauseGlassIcon size="1.4em" />
            ) : (
              <PlayGlassIcon size="1.4em" />
            )}
          </Button>
        </div>
      </div>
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

// ref: c4b613379e72
