import { useEffect, useRef } from 'react'
import type { ArtTheme } from '../../lib/onboardingArt'

// Small on purpose: stretched to the screen it is soft by itself, so nothing needs a live blur.
const WIDTH = 288
const HEIGHT = 180
const SPRITE = 256
const FRAME_MS = 1000 / 30
// After this long on one screen the light slows down and rests; a new step wakes it.
const DEFAULT_MOTION_MS = 45_000
const MOTION_MS =
  Number(import.meta.env.VITE_ONBOARDING_MOTION_MS) || DEFAULT_MOTION_MS
const SLOWDOWN_MS = 6000

interface Arms {
  color: string
  alpha: number
  /** Seconds for one turn; negative turns the other way. */
  turn: number
  /** Centre, as a share of the field. */
  x: number
  y: number
}

const ARMS: readonly Arms[] = [
  { color: '--stage-accent', alpha: 0.6, turn: 46, x: 0.5, y: 0.5 },
  { color: '--stage-deep', alpha: 0.7, turn: -62, x: 0.62, y: 0.46 },
]

// Light bent by moving water: each band is a bright thread in a wide soft body.
const BANDS = [
  { y: 0.2, height: 0.13, length: 1.3, speed: 0.11, alpha: 1 },
  { y: 0.47, height: 0.2, length: 0.85, speed: -0.08, alpha: 0.7 },
  { y: 0.8, height: 0.12, length: 1.7, speed: 0.14, alpha: 0.9 },
] as const
const THREADS = [
  { width: 34, alpha: 0.05 },
  { width: 17, alpha: 0.07 },
  { width: 7, alpha: 0.1 },
  { width: 2.2, alpha: 0.16 },
] as const
const BAND_STEP = 8

function drawBands(ctx: CanvasRenderingContext2D, seconds: number): void {
  for (const band of BANDS) {
    const path = new Path2D()
    for (let x = -BAND_STEP; x <= WIDTH + BAND_STEP; x += BAND_STEP) {
      const at = (x / WIDTH) * Math.PI * 2 * band.length
      const drift = seconds * band.speed
      const wave =
        Math.sin(at + drift * 2) * 0.6 + Math.sin(at * 1.9 - drift * 3) * 0.4
      path.lineTo(x, (band.y + wave * band.height) * HEIGHT)
    }
    for (const thread of THREADS) {
      ctx.globalAlpha = band.alpha * thread.alpha
      ctx.lineWidth = thread.width
      ctx.stroke(path)
    }
  }
}

/** Three soft arms from one centre, drawn once and only turned after that. */
function pinwheel(color: string): HTMLCanvasElement | null {
  const sprite = document.createElement('canvas')
  sprite.width = SPRITE
  sprite.height = SPRITE
  const ctx = sprite.getContext('2d')
  if (!ctx) return null
  const mid = SPRITE / 2
  const arms = ctx.createConicGradient(0, mid, mid)
  for (let i = 0; i < 3; i++) {
    arms.addColorStop(i / 3, 'transparent')
    arms.addColorStop(i / 3 + 0.12, 'black')
    arms.addColorStop(i / 3 + 0.24, 'transparent')
  }
  arms.addColorStop(1, 'transparent')
  ctx.fillStyle = arms
  ctx.fillRect(0, 0, SPRITE, SPRITE)
  const fade = ctx.createRadialGradient(mid, mid, 0, mid, mid, mid)
  fade.addColorStop(0.05, 'transparent')
  fade.addColorStop(0.35, 'black')
  fade.addColorStop(1, 'transparent')
  ctx.globalCompositeOperation = 'destination-in'
  ctx.fillStyle = fade
  ctx.fillRect(0, 0, SPRITE, SPRITE)
  // The shape is only alpha up to here, which keeps grey out of the soft edges.
  ctx.globalCompositeOperation = 'source-in'
  ctx.fillStyle = color
  ctx.fillRect(0, 0, SPRITE, SPRITE)
  return sprite
}

/** LightField turns the arms of light on one small canvas, only while it is on screen in an active tab. */
export function LightField({
  theme,
  scene,
}: {
  theme: ArtTheme
  /** A new value wakes the light again. */
  scene: string
}) {
  const ref = useRef<HTMLCanvasElement>(null)
  // Kept across scenes, so the light goes on from where it rested.
  const clock = useRef(0)
  useEffect(() => {
    const canvas = ref.current
    if (!canvas || typeof CanvasRenderingContext2D === 'undefined') return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const style = getComputedStyle(canvas)
    const layers = ARMS.flatMap((arm) => {
      const sprite = pinwheel(style.getPropertyValue(arm.color).trim())
      return sprite ? [{ ...arm, sprite }] : []
    })
    const size = WIDTH * 1.7
    const beam = style.getPropertyValue('--stage-beam').trim()
    let frame = 0
    let last = 0
    let ran = 0
    let onScreen = true

    const paint = (at: number) => {
      ctx.setTransform(1, 0, 0, 1, 0, 0)
      ctx.clearRect(0, 0, WIDTH, HEIGHT)
      for (const { sprite, alpha, turn, x, y } of layers) {
        const sway = Math.sin(at / 5200 + x * 9) * 0.05
        ctx.setTransform(1, 0, 0, 1, (x + sway) * WIDTH, (y - sway) * HEIGHT)
        ctx.rotate((at / 1000 / turn) * Math.PI * 2)
        ctx.globalAlpha = alpha
        ctx.drawImage(sprite, -size / 2, -size / 2, size, size)
      }
      ctx.setTransform(1, 0, 0, 1, 0, 0)
      ctx.strokeStyle = beam
      ctx.globalCompositeOperation = 'lighter'
      drawBands(ctx, at / 1000)
      ctx.globalCompositeOperation = 'source-over'
    }
    const tick = (now: number) => {
      const passed = now - last
      if (passed >= FRAME_MS) {
        // A pause must not turn into a jump.
        const step = Math.min(passed, FRAME_MS * 3)
        last = now
        ran += step
        const left = (MOTION_MS + SLOWDOWN_MS - ran) / SLOWDOWN_MS
        if (left <= 0) {
          frame = 0
          return
        }
        clock.current += step * Math.min(1, left)
        paint(clock.current)
      }
      frame = requestAnimationFrame(tick)
    }
    const sync = () => {
      const run = onScreen && !document.hidden && ran < MOTION_MS + SLOWDOWN_MS
      if (run && frame === 0) frame = requestAnimationFrame(tick)
      if (!run) {
        cancelAnimationFrame(frame)
        frame = 0
      }
    }
    const seen = new IntersectionObserver(([entry]) => {
      onScreen = entry?.isIntersecting ?? true
      sync()
    })
    paint(clock.current)
    sync()
    seen.observe(canvas)
    document.addEventListener('visibilitychange', sync)
    return () => {
      cancelAnimationFrame(frame)
      seen.disconnect()
      document.removeEventListener('visibilitychange', sync)
    }
  }, [theme, scene])
  return (
    <canvas
      ref={ref}
      width={WIDTH}
      height={HEIGHT}
      className="absolute inset-0 size-full"
    />
  )
}

// ref: c605b5049359
