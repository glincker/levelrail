import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  type BandSlot,
  type CanvasPositions,
  NODE_WIDTH,
} from '../../lib/infraCanvasLayout'
import { cn } from '@/lib/utils'

const PAD_X = 40
const PAD_Y = 28

const BAND_FILL: Record<BandSlot['band'], string> = {
  edge: 'fill-primary/[0.05]',
  service: 'fill-foreground/[0.03]',
  data: 'fill-primary/[0.03]',
  host: 'fill-foreground/[0.02]',
}

// The three levels drawn as soft strips behind the nodes, wide enough to hold dragged ones.
function InfraCanvasBandsBase({
  bands,
  positions,
}: {
  bands: BandSlot[]
  positions: CanvasPositions
}) {
  const { t } = useTranslation('infraCanvas')
  const xs = Object.values(positions).map((p) => p.x)
  if (bands.length === 0 || xs.length === 0) return null
  const x = Math.min(...xs) - PAD_X
  const width = Math.max(...xs) + NODE_WIDTH + PAD_X - x
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width="1"
      height="1"
      aria-hidden="true"
    >
      {bands.map((b) => (
        <g key={b.band}>
          <rect
            x={x}
            y={b.y - PAD_Y}
            width={width}
            height={b.height + PAD_Y * 2}
            rx={20}
            className={cn(BAND_FILL[b.band], 'stroke-border/60')}
            strokeWidth={1}
          />
          <text
            x={x + 16}
            y={b.y - PAD_Y + 18}
            className="fill-muted-foreground text-[11px] font-medium uppercase tracking-wider"
          >
            {t(`band.${b.band}`)}
          </text>
        </g>
      ))}
    </svg>
  )
}

export const InfraCanvasBands = memo(InfraCanvasBandsBase)
