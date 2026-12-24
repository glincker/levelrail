import { useId } from 'react'
import type { VisualCompareArea } from '../../queries/visualCompare'

export interface PictureSize {
  width: number
  height: number
}

interface ComparePictureProps {
  size: PictureSize
  /** The picture on the left of the divider, or the only one. */
  src: string
  /** Shown to the right of split when set. */
  overSrc?: string
  /** Divider position, 0 to 100. */
  split?: number
  areas: VisualCompareArea[]
  label: string
}

// SVG rather than stacked images: the divider and the changed areas are plain
// attributes, so they scale with the picture and need no inline style.
export function ComparePicture({
  size,
  src,
  overSrc,
  split = 50,
  areas,
  label,
}: ComparePictureProps) {
  const clipId = useId()
  const { width, height } = size
  const x = (width * split) / 100
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label={label}
      className="block h-auto w-full rounded-lg border border-border bg-muted"
    >
      <image
        href={src}
        width={width}
        height={height}
        preserveAspectRatio="xMinYMin meet"
      />
      {overSrc ? (
        <>
          <clipPath id={clipId}>
            <rect x={x} y={0} width={width - x} height={height} />
          </clipPath>
          <image
            href={overSrc}
            width={width}
            height={height}
            preserveAspectRatio="xMinYMin meet"
            clipPath={`url(#${clipId})`}
          />
        </>
      ) : null}
      {areas.map((a) => (
        <rect
          key={`${a.x}-${a.y}-${a.width}-${a.height}`}
          x={a.x * width}
          y={a.y * height}
          width={a.width * width}
          height={a.height * height}
          rx={3}
          vectorEffect="non-scaling-stroke"
          className="fill-tone-warning/10 stroke-tone-warning stroke-2"
        />
      ))}
      {overSrc ? (
        <line
          x1={x}
          x2={x}
          y1={0}
          y2={height}
          vectorEffect="non-scaling-stroke"
          className="stroke-primary stroke-2"
        />
      ) : null}
    </svg>
  )
}
