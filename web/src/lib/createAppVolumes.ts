import { z } from 'zod'
import type { AppVolume } from '../types/appDetail'

export interface StorageRow {
  name: string
  path: string
}

// Mirrors volumeNameRe (internal/api/apps_volumes_attach.go).
const NAME_PATTERN = /^[a-z][a-z0-9-]*$/

export type StorageRowError = 'path' | 'name' | 'duplicate'

// Mirrors the CLI's --volume default: "/var/lib/data" becomes "data".
export function volumeNameFromPath(path: string): string {
  const last = path.split('/').filter(Boolean).pop() ?? ''
  const name = last
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  if (/^[a-z]/.test(name)) return name
  return name ? `data-${name}` : 'data'
}

function resolved(row: StorageRow): StorageRow {
  const path = row.path.trim().replace(/(?<=.)\/+$/, '')
  return { path, name: row.name.trim() || volumeNameFromPath(path) }
}

export function storageRowError(
  rows: readonly StorageRow[],
  index: number,
): StorageRowError | null {
  const row = rows[index]
  if (!row || (!row.path.trim() && !row.name.trim())) return null
  const { name, path } = resolved(row)
  if (!path.startsWith('/') || path.length < 2 || path.includes(':')) {
    return 'path'
  }
  if (!NAME_PATTERN.test(name)) return 'name'
  const clash = rows.slice(0, index).some((other) => {
    if (!other.path.trim()) return false
    const o = resolved(other)
    return o.path === path || o.name === name
  })
  return clash ? 'duplicate' : null
}

export const storageRowsSchema = z
  .array(z.object({ name: z.string(), path: z.string() }))
  .refine(
    (rows) => rows.every((_, i) => storageRowError(rows, i) === null),
    'Fix the storage rows',
  )

// An imported plan's volumes as editable rows. Host paths are not attachable here.
export function storageRowsFrom(
  volumes: readonly {
    name?: string
    host_path?: string
    container_path: string
  }[],
): StorageRow[] {
  return volumes
    .filter((v) => !v.host_path)
    .map((v) => ({
      path: v.container_path,
      name: v.name && NAME_PATTERN.test(v.name) ? v.name : '',
    }))
}

// Blank rows are dropped; undefined keeps the field out of the request.
export function volumesPayload(
  rows: readonly StorageRow[] | undefined,
): AppVolume[] | undefined {
  const out = (rows ?? [])
    .filter((r) => r.path.trim())
    .map(resolved)
    .map((r) => ({ name: r.name, container_path: r.path }))
  return out.length > 0 ? out : undefined
}

export function storagePaths(
  rows: readonly StorageRow[] | undefined,
): string[] {
  return (volumesPayload(rows) ?? []).map((v) => v.container_path)
}
