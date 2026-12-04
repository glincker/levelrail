import { useMemo } from 'react'
import {
  FINDER,
  EYE_FILL,
  MODULE_FILL,
  QR_QUIET,
  buildQrModel,
  dataPath,
  finderOrigins,
  markBox,
} from './qrModel'

/** Brand colored QR with rounded modules, ring-and-dot eyes and a centre mark, always on a light tile. */
export default function BrandQr({
  value,
  label,
  size,
  logoSvg,
}: {
  value: string
  label: string
  size: number
  logoSvg?: string
}) {
  const model = useMemo(() => buildQrModel(value), [value])
  const withMark = Boolean(logoSvg)
  const d = useMemo(() => dataPath(model, withMark), [model, withMark])
  const mark = markBox(model.size)
  const full = model.size + QR_QUIET * 2
  return (
    <svg
      role="img"
      aria-label={label}
      width={size}
      height={size}
      viewBox={`0 0 ${full} ${full}`}
      className="block"
      shapeRendering="geometricPrecision"
    >
      <rect width={full} height={full} rx={1.5} className="fill-white" />
      <g transform={`translate(${QR_QUIET} ${QR_QUIET})`}>
        <path d={d} className={MODULE_FILL} data-qr="data" />
        {finderOrigins(model.size).map(([fx, fy]) => (
          <g key={`${fx}-${fy}`} data-qr="finder">
            <rect
              x={fx}
              y={fy}
              width={FINDER}
              height={FINDER}
              rx={2}
              className={MODULE_FILL}
            />
            <rect
              x={fx + 1}
              y={fy + 1}
              width={FINDER - 2}
              height={FINDER - 2}
              rx={1.2}
              className="fill-white"
            />
            <rect
              x={fx + 2}
              y={fy + 2}
              width={FINDER - 4}
              height={FINDER - 4}
              rx={1}
              className={EYE_FILL}
            />
          </g>
        ))}
        {logoSvg ? (
          // An image reference never runs script, and travels with downloads.
          <image
            data-qr="mark"
            href={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(logoSvg)}`}
            x={mark.start + 0.5}
            y={mark.start + 0.5}
            width={mark.width - 1}
            height={mark.width - 1}
          />
        ) : null}
      </g>
    </svg>
  )
}
