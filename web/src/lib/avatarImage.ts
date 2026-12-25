// Turns a picked file or generated art into a small square image, so the server never sees the original.

export const AVATAR_FILE_TYPES = [
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
] as const

/** Largest file the browser will open. It is resized here and never sent as is. */
export const AVATAR_SOURCE_MAX_BYTES = Number(
  import.meta.env.VITE_ACCOUNT_AVATAR_SOURCE_MAX_BYTES ?? 26214400,
)
/** Side in pixels of the square that is uploaded. */
export const AVATAR_OUTPUT_PX = Number(
  import.meta.env.VITE_ACCOUNT_AVATAR_OUTPUT_PX ?? 512,
)
export const AVATAR_ZOOM_MAX = 4

const JPEG_QUALITY = 0.92

export interface CropView {
  zoom: number
  /** Shift from the center as a share of the square's side, so it does not depend on the size drawn. */
  x: number
  y: number
}
export const CENTERED: CropView = { zoom: 1, x: 0, y: 0 }

/** Keeps the picture covering the whole square, whatever the zoom and shift. */
export function clampView(
  width: number,
  height: number,
  view: CropView,
): CropView {
  const zoom = Math.min(AVATAR_ZOOM_MAX, Math.max(1, view.zoom))
  const short = Math.min(width, height)
  const limit = (side: number, v: number) => {
    const slack = ((side / short) * zoom - 1) / 2
    return Math.min(slack, Math.max(-slack, v))
  }
  return { zoom, x: limit(width, view.x), y: limit(height, view.y) }
}

export function drawCrop(
  canvas: HTMLCanvasElement,
  image: ImageBitmap,
  view: CropView,
): void {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const side = canvas.width
  const v = clampView(image.width, image.height, view)
  const scale = (side / Math.min(image.width, image.height)) * v.zoom
  const w = image.width * scale
  const h = image.height * scale
  ctx.imageSmoothingQuality = 'high'
  ctx.clearRect(0, 0, side, side)
  ctx.drawImage(
    image,
    (side - w) / 2 + v.x * side,
    (side - h) / 2 + v.y * side,
    w,
    h,
  )
}

/** Decodes a file upright and keeps a copy no larger than the crop can use, so a big photo does not stay in memory. */
export async function loadAvatarSource(file: Blob): Promise<ImageBitmap> {
  const full = await createImageBitmap(file)
  const factor = (AVATAR_OUTPUT_PX * 2) / Math.min(full.width, full.height)
  if (factor >= 1) return full
  try {
    return await createImageBitmap(full, {
      resizeWidth: Math.max(1, Math.round(full.width * factor)),
      resizeHeight: Math.max(1, Math.round(full.height * factor)),
      resizeQuality: 'high',
    })
  } finally {
    full.close()
  }
}

function toBlob(
  canvas: HTMLCanvasElement,
  type: string,
  quality?: number,
): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob(
      (blob) => {
        if (blob) resolve(blob)
        else reject(new Error('the image could not be encoded'))
      },
      type,
      quality,
    )
  })
}

/** PNG while it fits, which keeps transparency; otherwise JPEG on white. */
export async function canvasToAvatar(
  canvas: HTMLCanvasElement,
  maxBytes: number,
  opaque: boolean,
): Promise<Blob> {
  if (!opaque) {
    const png = await toBlob(canvas, 'image/png')
    if (png.size <= maxBytes) return png
  }
  const flat = document.createElement('canvas')
  flat.width = canvas.width
  flat.height = canvas.height
  const ctx = flat.getContext('2d')
  if (!ctx) throw new Error('no 2d canvas')
  ctx.fillStyle = 'white'
  ctx.fillRect(0, 0, flat.width, flat.height)
  ctx.drawImage(canvas, 0, 0)
  return toBlob(flat, 'image/jpeg', JPEG_QUALITY)
}

// A serialized picture cannot see the page's CSS variables, so their values are written in.
export function resolveTokens(markup: string, source: Element): string {
  const styles = getComputedStyle(source)
  return markup.replace(/var\((--[\w-]+)\)/g, (_, name: string) => {
    const value = styles.getPropertyValue(name).trim()
    if (!value) throw new Error('the image colors are not loaded')
    return value
  })
}

/** Draws the art on a canvas. A data URL, because the page policy blocks blob images. */
export async function svgToAvatar(
  svg: SVGSVGElement,
  maxBytes: number,
): Promise<Blob> {
  const copy = svg.cloneNode(true) as SVGSVGElement
  copy.setAttribute('width', String(AVATAR_OUTPUT_PX))
  copy.setAttribute('height', String(AVATAR_OUTPUT_PX))
  const image = new Image()
  image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(
    resolveTokens(new XMLSerializer().serializeToString(copy), svg),
  )}`
  await image.decode()
  const canvas = document.createElement('canvas')
  canvas.width = AVATAR_OUTPUT_PX
  canvas.height = AVATAR_OUTPUT_PX
  canvas
    .getContext('2d')
    ?.drawImage(image, 0, 0, AVATAR_OUTPUT_PX, AVATAR_OUTPUT_PX)
  return canvasToAvatar(canvas, maxBytes, true)
}

// ref: c959041109da
