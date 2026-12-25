import '@/styles/material.css'
import { useId, type ReactNode } from 'react'
import {
  AVATAR_PALETTES,
  seededRandom,
  type AvatarPalette,
} from '../../lib/generatedAvatar'

const rand = seededRandom('stage')
const STARS = Array.from({ length: 26 }, () => ({
  x: Math.round(rand() * 200),
  y: Math.round(rand() * 200),
  r: 0.3 + rand() * 0.6,
}))

/** The lit glass panel holding the large live preview. Its light follows the chosen colors. */
export function AvatarStage({
  palette,
  children,
  footer,
}: {
  palette: AvatarPalette
  children: ReactNode
  footer: ReactNode
}) {
  const uid = `s${useId().replace(/\W/g, '')}`
  const [, mid, light] = AVATAR_PALETTES[palette]
  return (
    <div className="glass glass-thin relative isolate flex items-center gap-4 overflow-hidden rounded-2xl p-4 sm:min-h-72 sm:flex-col sm:justify-center">
      <svg
        viewBox="0 0 200 200"
        preserveAspectRatio="xMidYMid slice"
        aria-hidden="true"
        className="absolute inset-0 -z-10 size-full"
      >
        {[
          { id: 'a', color: mid, cx: 40, cy: 30, r: 130 },
          { id: 'b', color: light, cx: 180, cy: 190, r: 110 },
        ].map((g) => (
          <g key={g.id}>
            <radialGradient id={uid + g.id}>
              <stop offset="0" stopColor={g.color} stopOpacity="0.4" />
              <stop offset="1" stopColor={g.color} stopOpacity="0" />
            </radialGradient>
            <circle cx={g.cx} cy={g.cy} r={g.r} fill={`url(#${uid}${g.id})`} />
          </g>
        ))}
        <g className="fill-foreground/50">
          {STARS.map((s, i) => (
            <circle key={i} cx={s.x} cy={s.y} r={s.r} />
          ))}
        </g>
      </svg>
      <div className="relative size-28 shrink-0 overflow-hidden rounded-full shadow-xl ring-4 ring-background/40 sm:size-40">
        {children}
      </div>
      <div className="flex min-w-0 flex-col items-start gap-1.5 sm:items-center sm:text-center">
        {footer}
      </div>
    </div>
  )
}

// ref: 17ca883d3b27
