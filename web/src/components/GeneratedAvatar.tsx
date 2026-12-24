import { useId, type ReactNode, type Ref } from 'react'
import { avatarInitials } from '../lib/avatar'
import {
  AVATAR_PALETTES,
  defaultAvatarPalette,
  seededRandom,
  type AvatarPalette,
  type AvatarStyle,
} from '../lib/generatedAvatar'
import '@/styles/avatar-tokens.css'

type Rand = () => number
interface Art {
  rand: Rand
  colors: readonly [string, string, string]
  /** Prefix for gradient ids, unique per rendered avatar. */
  uid: string
  initials: string
}

const between = (rand: Rand, lo: number, hi: number) => lo + rand() * (hi - lo)
const r1 = (n: number) => Math.round(n * 10) / 10

function Glow({
  id,
  color,
  cx,
  cy,
  r,
}: {
  id: string
  color: string
  cx: number
  cy: number
  r: number
}) {
  return (
    <>
      <radialGradient id={id}>
        <stop offset="0" stopColor={color} stopOpacity="0.95" />
        <stop offset="1" stopColor={color} stopOpacity="0" />
      </radialGradient>
      <circle cx={r1(cx)} cy={r1(cy)} r={r1(r)} fill={`url(#${id})`} />
    </>
  )
}

function aurora({ rand, colors, uid }: Art) {
  return [colors[1], colors[2], colors[1], colors[2]].map((color, i) => (
    <Glow
      key={i}
      id={`${uid}g${String(i)}`}
      color={color}
      cx={between(rand, i % 2 === 0 ? 0 : 55, i % 2 === 0 ? 45 : 100)}
      cy={between(rand, i < 2 ? 0 : 55, i < 2 ? 45 : 100)}
      r={between(rand, 38, 62)}
    />
  ))
}

function orbit({ rand, colors, uid }: Art) {
  const tilt = between(rand, -50, 50)
  return (
    <>
      {Array.from({ length: 14 }, (_, i) => (
        <circle
          key={i}
          cx={r1(rand() * 100)}
          cy={r1(rand() * 100)}
          r={r1(between(rand, 0.3, 0.9))}
          fill="var(--avatar-ink)"
          opacity="0.6"
        />
      ))}
      <linearGradient id={`${uid}p`} x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" stopColor={colors[2]} />
        <stop offset="1" stopColor={colors[1]} />
      </linearGradient>
      <circle
        cx="50"
        cy="50"
        r={r1(between(rand, 15, 21))}
        fill={`url(#${uid}p)`}
      />
      <g transform={`rotate(${String(r1(tilt))} 50 50)`} fill="none">
        {[30, 41].map((rx) => {
          const ry = rx * between(rand, 0.32, 0.6)
          const at = rand() * Math.PI * 2
          return (
            <g key={rx}>
              <ellipse
                cx="50"
                cy="50"
                rx={rx}
                ry={r1(ry)}
                stroke={colors[2]}
                strokeWidth="1.4"
                opacity="0.55"
              />
              <circle
                cx={r1(50 + Math.cos(at) * rx)}
                cy={r1(50 + Math.sin(at) * ry)}
                r={r1(between(rand, 3, 5))}
                fill={colors[2]}
              />
            </g>
          )
        })}
      </g>
    </>
  )
}

function prism({ rand, colors }: Art) {
  const step = 25
  // Shared corners move a little, so the facets never leave gaps.
  const pts = Array.from({ length: 25 }, (_, i) => {
    const [cx, cy] = [i % 5, Math.floor(i / 5)]
    const inner = (v: number) => (v > 0 && v < 4 ? between(rand, -8, 8) : 0)
    return `${String(r1(cx * step + inner(cx)))},${String(r1(cy * step + inner(cy)))}`
  })
  return Array.from({ length: 16 }, (_, i) => {
    const a = Math.floor(i / 4) * 5 + (i % 4)
    const [tl, tr, bl, br] = [pts[a], pts[a + 1], pts[a + 5], pts[a + 6]]
    const split =
      rand() > 0.5
        ? [`${tl} ${tr} ${bl}`, `${tr} ${br} ${bl}`]
        : [`${tl} ${tr} ${br}`, `${tl} ${br} ${bl}`]
    return split.map((points) => (
      <polygon
        key={points}
        points={points}
        fill={rand() > 0.4 ? colors[1] : colors[2]}
        opacity={r1(between(rand, 0.2, 1))}
      />
    ))
  })
}

function waves({ rand, colors }: Art) {
  return [0, 1, 2, 3].map((i) => {
    const y = 26 + i * 18
    const amp = between(rand, 7, 15) * (rand() > 0.5 ? 1 : -1)
    const mid = between(rand, 35, 65)
    return (
      <path
        key={i}
        d={`M0 ${String(y)} C ${String(r1(mid / 2))} ${String(r1(y - amp))}, ${String(r1(mid))} ${String(r1(y + amp))}, 100 ${String(r1(y - amp / 2))} V100 H0 Z`}
        fill={i % 2 === 0 ? colors[1] : colors[2]}
        opacity={0.35 + i * 0.15}
      />
    )
  })
}

function bloom({ rand, colors }: Art) {
  const petals = 6 + Math.floor(rand() * 5)
  const turn = rand() * 60
  const ring = (n: number, ry: number, rx: number, color: string) =>
    Array.from({ length: n }, (_, i) => (
      <ellipse
        key={`${color}${String(i)}`}
        cx="50"
        cy={50 - ry}
        rx={r1(rx)}
        ry={ry}
        fill={color}
        opacity="0.5"
        transform={`rotate(${String(r1(turn + (i * 360) / n))} 50 50)`}
      />
    ))
  return (
    <>
      {ring(petals, 21, between(rand, 9, 14), colors[1])}
      {ring(petals, 12, between(rand, 5, 8), colors[2])}
      <circle cx="50" cy="50" r="6" fill="var(--avatar-ink)" opacity="0.9" />
    </>
  )
}

function rails({ rand, colors, uid }: Art) {
  return (
    <g transform={`rotate(${String(rand() > 0.5 ? -35 : 35)} 50 50)`}>
      <linearGradient id={`${uid}r`}>
        <stop offset="0" stopColor={colors[1]} />
        <stop offset="1" stopColor={colors[2]} />
      </linearGradient>
      {[0, 1, 2, 3, 4, 5].map((i) => {
        const x = r1(between(rand, -10, 40))
        const y = 9 + i * 14.5
        const width = r1(between(rand, 35, 75))
        return (
          <g key={i}>
            <rect
              x={x}
              y={y + 2.5}
              width={width}
              height="9"
              rx="4.5"
              opacity="0.35"
            />
            <rect
              x={x}
              y={y}
              width={width}
              height="9"
              rx="4.5"
              fill={`url(#${uid}r)`}
            />
            <rect
              x={x + 4}
              y={y + 1.5}
              width={width - 8}
              height="1.6"
              rx="0.8"
              fill="var(--avatar-ink)"
              opacity="0.45"
            />
          </g>
        )
      })}
    </g>
  )
}

function pixels({ rand, colors }: Art) {
  return Array.from({ length: 28 }, (_, i) => {
    const [col, row] = [i % 4, Math.floor(i / 4)]
    if (rand() < 0.45) return null
    const fill = rand() > 0.35 ? colors[2] : colors[1]
    return [col, 6 - col]
      .filter((c, at, all) => all.indexOf(c) === at)
      .map((c) => (
        <rect
          key={`${String(c)}-${String(row)}`}
          x={15.5 + c * 10}
          y={15.5 + row * 10}
          width="9"
          height="9"
          rx="2.2"
          fill={fill}
        />
      ))
  })
}

function buddy({ rand, colors, uid }: Art) {
  const look = between(rand, -4, 4)
  const gap = between(rand, 10, 15)
  const eye = between(rand, 3.4, 5)
  const smile = between(rand, 3, 10)
  const top = between(rand, 26, 34)
  return (
    <>
      <linearGradient id={`${uid}b`} x1="0" y1="0" x2="0.6" y2="1">
        <stop offset="0" stopColor={colors[2]} />
        <stop offset="1" stopColor={colors[1]} />
      </linearGradient>
      <rect
        x="19"
        y={r1(top)}
        width="62"
        height="90"
        rx={r1(between(rand, 18, 31))}
        fill={`url(#${uid}b)`}
      />
      <g fill={colors[0]}>
        {[-gap, gap].map((dx) => (
          <circle
            key={dx}
            cx={r1(50 + dx + look)}
            cy={r1(top + 23)}
            r={r1(eye)}
          />
        ))}
      </g>
      <path
        d={`M${String(r1(43 + look))} ${String(r1(top + 34))} q7 ${String(r1(smile))} 14 0`}
        fill="none"
        stroke={colors[0]}
        strokeWidth="3"
        strokeLinecap="round"
      />
    </>
  )
}

function monogram({ rand, colors, uid, initials }: Art) {
  return (
    <>
      <Glow
        id={`${uid}m`}
        color={colors[1]}
        cx={between(rand, 0, 100)}
        cy={between(rand, 0, 30)}
        r={95}
      />
      <Glow
        id={`${uid}n`}
        color={colors[2]}
        cx={between(rand, 0, 100)}
        cy={104}
        r={48}
      />
      <text
        x="50"
        y="51"
        textAnchor="middle"
        dominantBaseline="central"
        fontFamily="system-ui, sans-serif"
        fontSize="38"
        fontWeight="650"
        fill="var(--avatar-ink)"
      >
        {initials}
      </text>
    </>
  )
}

const ART: Record<AvatarStyle, (art: Art) => ReactNode> = {
  monogram,
  aurora,
  orbit,
  prism,
  waves,
  bloom,
  rails,
  pixels,
  buddy,
}

// Gradients only, no filters: many of these can be on screen at once.
export function GeneratedAvatar({
  id,
  name,
  variant,
  palette,
  svgRef,
}: {
  /** The seed: the same id always draws the same art. */
  id: string
  name: string
  variant: AvatarStyle
  palette?: AvatarPalette
  svgRef?: Ref<SVGSVGElement>
}) {
  const uid = `a${useId().replace(/\W/g, '')}`
  const colors = AVATAR_PALETTES[palette ?? defaultAvatarPalette(id)]
  const art = ART[variant]({
    rand: seededRandom(`${variant}:${id}`),
    colors,
    uid,
    initials: avatarInitials(name),
  })
  return (
    <svg
      ref={svgRef}
      viewBox="0 0 100 100"
      aria-hidden="true"
      // Menu buttons size every nested svg as an icon, so this one has to insist.
      className="absolute inset-0 !size-full"
    >
      <rect width="100" height="100" fill={colors[0]} />
      {art}
    </svg>
  )
}
