import { formatBytes } from '../../lib/format'
import type { ImageEntry } from '../../queries/imageInventory'

export function sizeLabel(bytes: number): string {
  return bytes > 0 ? formatBytes(bytes) : '0 B'
}

export function imageTitle(e: ImageEntry): string | null {
  return e.tags[0] ?? null
}

export function shortId(id: string): string {
  return id.replace(/^sha256:/, '').slice(0, 12)
}
