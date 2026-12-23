import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'
import type { MeshConnectivity, MeshPairStatus } from '../../../types/nodeMoves'
import { linkPath, type Box } from './meshGeometry'

// Dash patterns keep the states apart without relying on colour.
const LINE: Record<MeshPairStatus, { className: string; dash?: string }> = {
  ok: { className: 'stroke-tone-success-solid' },
  degraded: {
    className: 'stroke-tone-warning-solid motion-safe:animate-pulse',
    dash: '10 5',
  },
  down: {
    className: 'stroke-tone-danger-solid motion-safe:animate-pulse',
    dash: '6 6',
  },
  unknown: { className: 'stroke-tone-neutral-solid', dash: '2 6' },
}

interface Line {
  key: string
  d: string
  status: MeshPairStatus
  label: string
}

// Offsets ignore CSS zoom, so these stay in the stage's own units.
function boxOf(el: HTMLElement, root: HTMLElement): Box {
  let x = 0
  let y = 0
  for (
    let at: HTMLElement | null = el;
    at && at !== root;
    at = at.offsetParent as HTMLElement | null
  ) {
    x += at.offsetLeft
    y += at.offsetTop
  }
  return { x, y, w: el.offsetWidth, h: el.offsetHeight }
}

// Private network health drawn between the server cards of the same stage.
export function MeshLines({ mesh }: { mesh: MeshConnectivity }) {
  const t = useUntypedNamespaceT('canvas')
  const svg = useRef<SVGSVGElement>(null)
  const [lines, setLines] = useState<Line[]>([])

  const measure = useCallback(() => {
    const root = svg.current?.parentElement
    if (!root) return
    const cards = new Map(
      [...root.querySelectorAll<HTMLElement>('[data-server-id]')].map((el) => [
        el.dataset.serverId,
        el,
      ]),
    )
    const nameOf = (id: string) =>
      mesh.nodes.find((n) => n.id === id)?.name ?? id
    const next = mesh.pairs.flatMap((p): Line[] => {
      const a = cards.get(p.a)
      const b = cards.get(p.b)
      if (!a || !b) return []
      return [
        {
          key: `${p.a}:${p.b}`,
          d: linkPath(boxOf(a, root), boxOf(b, root)),
          status: p.status,
          label: t('zones.meshLines.label', {
            a: nameOf(p.a),
            b: nameOf(p.b),
            status: t(`zones.meshLines.status.${p.status}`),
          }),
        },
      ]
    })
    setLines((prev) =>
      JSON.stringify(prev) === JSON.stringify(next) ? prev : next,
    )
  }, [mesh, t])

  // Every render, since cards move when workloads or servers change.
  useLayoutEffect(measure)

  useEffect(() => {
    const root = svg.current?.parentElement
    if (!root || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(root)
    root
      .querySelectorAll('[data-server-id]')
      .forEach((card) => ro.observe(card))
    return () => ro.disconnect()
  }, [measure])

  return (
    <svg
      ref={svg}
      role="group"
      aria-label={t('zones.meshLines.group')}
      className="pointer-events-none absolute inset-0 size-full overflow-visible max-sm:hidden"
    >
      {lines.map((line) => (
        <g key={line.key} role="img" aria-label={line.label}>
          <title>{line.label}</title>
          <path
            d={line.d}
            fill="none"
            strokeWidth={2.5}
            strokeLinecap="round"
            strokeDasharray={LINE[line.status].dash}
            className={cn('pointer-events-auto', LINE[line.status].className)}
          />
        </g>
      ))}
    </svg>
  )
}

// ref: a608166b0149
