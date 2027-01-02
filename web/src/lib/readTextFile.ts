const parsedCap = Number(import.meta.env.VITE_TEXT_FILE_MAX_BYTES)

// Picked files here are keys, configs and manifests; the cap stops a wrong pick from freezing the tab.
export const MAX_TEXT_FILE_BYTES =
  Number.isFinite(parsedCap) && parsedCap > 0 ? Math.floor(parsedCap) : 1048576

export type ReadTextFailure = 'tooLarge' | 'binary' | 'unreadable'

export type ReadTextResult =
  { ok: true; text: string } | { ok: false; reason: ReadTextFailure }

/** Reads a picked file as UTF-8 text. It never rejects: a failure comes back as a reason. */
export async function readTextFile(
  file: File,
  maxBytes: number = MAX_TEXT_FILE_BYTES,
): Promise<ReadTextResult> {
  if (file.size > maxBytes) return { ok: false, reason: 'tooLarge' }
  let bytes: ArrayBuffer
  try {
    bytes = await file.arrayBuffer()
  } catch {
    return { ok: false, reason: 'unreadable' }
  }
  try {
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
    if (text.includes('\u0000')) return { ok: false, reason: 'binary' }
    return { ok: true, text }
  } catch {
    return { ok: false, reason: 'binary' }
  }
}

// ref: 26db4f479093
