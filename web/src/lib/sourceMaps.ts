import type { SourceMapFile } from '../queries/errorSourceMaps'
import { shellQuote } from './cliCommands'

// The release comes from whoever holds the DSN, so one with control characters is never put in a command.
const UNPRINTABLE = /\p{Cc}/u

export function usableRelease(release: string | undefined): string | null {
  return release && !UNPRINTABLE.test(release) ? release : null
}

// Without a known release the command reads the checked out commit, so it still runs as pasted.
export function sourceMapUploadArgs(
  app: string,
  release: string | null,
): string {
  const value = release ? shellQuote(release) : '"$(git rev-parse HEAD)"'
  return `apps errors sourcemaps upload ${shellQuote(app)} ./dist --release ${value}`
}

export interface SourceMapRelease {
  release: string
  files: SourceMapFile[]
  sizeBytes: number
  uploadedNs: number
}

// One row per release, newest upload first.
export function groupSourceMaps(maps: SourceMapFile[]): SourceMapRelease[] {
  const byRelease = new Map<string, SourceMapRelease>()
  for (const m of maps) {
    const row = byRelease.get(m.release) ?? {
      release: m.release,
      files: [],
      sizeBytes: 0,
      uploadedNs: 0,
    }
    row.files.push(m)
    row.sizeBytes += m.size_bytes
    row.uploadedNs = Math.max(row.uploadedNs, m.uploaded_ns)
    byRelease.set(m.release, row)
  }
  return [...byRelease.values()].sort((a, b) => b.uploadedNs - a.uploadedNs)
}

// ref: 9980d8718325
