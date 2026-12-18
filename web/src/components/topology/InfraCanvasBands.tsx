import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  type BandSlot,
  BADGE_RISE,
  type CanvasPositions,
  type Rect,
} from '../../lib/infraCanvasLayout'

const PAD_X = 40
const LABEL_GAP = 12

// Level names as quiet text in the left margin, no boxes: the map stays light.
function InfraCanvasBandsBase({
  bands,
  positions,
  above = false,
  avoid = [],
}: {
  bands: BandSlot[]
  positions: CanvasPositions
  // Phones have no left gutter: the name sits above its lane instead.
  above?: boolean
  // Open group frames: a label under their header would draw over the title.
  avoid?: readonly Rect[]
}) {
  const { t } = useTranslation('infraCanvas')
  const xs = Object.values(positions).map((p) => p.x)
  if (bands.length === 0 || xs.length === 0) return null
  const x = Math.min(...xs) - PAD_X
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width="1"
      height="1"
      aria-hidden="true"
    >
      {bands.map((b) => {
        const ly = above ? b.y - BADGE_RISE - LABEL_GAP : b.y + b.height / 2
        const lx = above ? x + PAD_X : x - LABEL_GAP
        if (
          above &&
          avoid.some(
            (r) =>
              lx >= r.x &&
              lx <= r.x + r.width &&
              ly >= r.y - LABEL_GAP &&
              ly <= r.y + r.height,
          )
        )
          return null
        return (
          <text
            key={b.band}
            x={lx}
            y={ly}
            textAnchor={above ? 'start' : 'end'}
            dominantBaseline="middle"
            className="fill-muted-foreground text-xs font-medium"
          >
            {t(`band.${b.band}`)}
          </text>
        )
      })}
    </svg>
  )
}

export const InfraCanvasBands = memo(InfraCanvasBandsBase)

// ref: fd5d574d52b6
