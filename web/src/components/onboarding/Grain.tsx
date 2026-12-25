import { useEffect, useRef } from 'react'

const WIDTH = 1280
const HEIGHT = 800
const TILE = 128

/** Grain breaks up the bands that large soft gradients show on screens. Painted once, never animated. */
export function Grain() {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (typeof CanvasRenderingContext2D === 'undefined') return
    const ctx = ref.current?.getContext('2d')
    const tile = document.createElement('canvas')
    tile.width = TILE
    tile.height = TILE
    const speck = tile.getContext('2d')
    if (!ctx || !speck) return
    const noise = speck.createImageData(TILE, TILE)
    for (let i = 0; i < noise.data.length; i += 4) {
      noise.data.fill(Math.random() < 0.5 ? 0 : 255, i, i + 3)
      noise.data[i + 3] = Math.random() * 8
    }
    speck.putImageData(noise, 0, 0)
    const pattern = ctx.createPattern(tile, 'repeat')
    if (!pattern) return
    ctx.fillStyle = pattern
    ctx.fillRect(0, 0, WIDTH, HEIGHT)
  }, [])
  return (
    <canvas
      ref={ref}
      width={WIDTH}
      height={HEIGHT}
      className="absolute inset-0 size-full object-cover"
    />
  )
}

// ref: 079414441ed4
