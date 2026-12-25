import type { TFunction } from 'i18next'
import { formatBytes } from '../../lib/format'

type T = TFunction<'unsavedData'>

export function sizeText(t: T, bytes: number, atLeast: boolean): string {
  const size = bytes > 0 ? formatBytes(bytes) : '0 B'
  return atLeast ? t('size.atLeast', { size }) : size
}

/** One folder is named, several are counted. */
export function whereText(t: T, folders: { path: string }[]): string {
  const [first] = folders
  return folders.length === 1 && first
    ? first.path
    : t('size.folders', { count: folders.length })
}

// ref: 736c8752ff40
