import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  type BandSlot,
  type CanvasPositions,
} from '../../lib/infraCanvasLayout'

const PAD_X = 40
const LABEL_GAP = 12

// Level names as quiet text in the left margin, no boxes: the map stays light.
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
  return (
    <svg
      className="pointer-events-none absolute left-0 top-0 overflow-visible"
      width="1"
      height="1"
      aria-hidden="true"
    >
      {bands.map((b) => (
        <text
          key={b.band}
          x={x - LABEL_GAP}
          y={b.y + b.height / 2}
          textAnchor="end"
          dominantBaseline="middle"
          className="fill-muted-foreground text-xs font-medium"
        >
          {t(`band.${b.band}`)}
        </text>
      ))}
    </svg>
  )
}

export const InfraCanvasBands = memo(InfraCanvasBandsBase)

// ref: fd5d574d52b6
